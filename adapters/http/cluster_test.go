package http_test

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/internal/reftasks"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/internal/workload"
	"github.com/jinhuang712/gotato/runtime/host"
	"github.com/jinhuang712/gotato/runtime/profile"
	"github.com/jinhuang712/gotato/runtime/record"
	"github.com/jinhuang712/gotato/runtime/store"
)

// ---- the instances ----------------------------------------------------------

// killStore is a member's view of the shared store. Once dead it fails
// every call, as a store does for a process that is gone.
type killStore struct {
	store.Records
	store.Liveness

	dead atomic.Bool
	// beating is held during a renewal, and while the member dies.
	beating sync.Mutex
}

func (s *killStore) store() store.Store { return store.Store{Records: s, Liveness: s} }

func (s *killStore) alive() error {
	if s.dead.Load() {
		return errCrashed
	}
	return nil
}

func (s *killStore) Create(ctx context.Context, id string, entries []record.Entry, h record.Header) error {
	if err := s.alive(); err != nil {
		return err
	}
	return s.Records.Create(ctx, id, entries, h)
}

func (s *killStore) Append(ctx context.Context, id string, after uint64, entries []record.Entry, h record.Header) error {
	if err := s.alive(); err != nil {
		return err
	}
	return s.Records.Append(ctx, id, after, entries, h)
}

func (s *killStore) Load(ctx context.Context, id string) (record.Loaded, error) {
	if err := s.alive(); err != nil {
		return record.Loaded{}, err
	}
	return s.Records.Load(ctx, id)
}

func (s *killStore) Log(ctx context.Context, id string, after uint64, limit int) ([]record.Entry, error) {
	if err := s.alive(); err != nil {
		return nil, err
	}
	return s.Records.Log(ctx, id, after, limit)
}

func (s *killStore) Beat(ctx context.Context, row store.InstanceRow, ttl time.Duration) error {
	s.beating.Lock()
	defer s.beating.Unlock()
	if err := s.alive(); err != nil {
		return err
	}
	return s.Liveness.Beat(ctx, row, ttl)
}

// die ends the member: every call fails from now on, and the Liveness row of
// instance, its name, is left as the last renewal of a dead process leaves it:
// alive for a while, and then expired by the store's clock.
func (s *killStore) die(instance string) error {
	// [CONCURRENCY] a renewal on its way ends first, so it cannot make the dead member's row live for its whole TTL again.
	s.beating.Lock()
	defer s.beating.Unlock()
	s.dead.Store(true)
	err := s.Liveness.Beat(context.Background(), store.InstanceRow{ID: instance}, deadRowTTL)
	// [LIVENESS] a row that expired already is as dead as the takeover needs it.
	if errors.Is(err, store.ErrExpired) {
		return nil
	}
	return err
}

// member is one Runner behind its own HTTP server.
type member struct {
	name   string
	runner *host.Runner
	store  *killStore
	server *httptest.Server
	killed atomic.Bool
}

// cluster is several instances over one shared store, and a proxy in front of
// them that hashes on the session-id header.
type cluster struct {
	t *testing.T
	// serve starts the server of the host name, client reaches it, and carrier
	// takes what the proxy sends on to the instances.
	serve     func(name string, handler http.Handler) *httptest.Server
	client    *http.Client
	carrier   http.RoundTripper
	backing   store.Store
	instances []*member
	proxy     *hashProxy
	front     *httptest.Server
	random    *rand.Rand
	mu        sync.Mutex
}

// clusterLiveness keeps every member's row alive through a late renewal, the
// one a test kills among them: until then it serves as the others do. A Runner
// refuses a write once its last renewal is older than 4/5 of the TTL, which a
// loaded machine reaches with 5 seconds. No test waits for this TTL to pass.
var clusterLiveness = host.Heartbeat{TTL: time.Minute, Wait: 5 * time.Second}

// deadRowTTL is how long the row of a killed member is still alive: the others
// wait for it to expire before they take its Sessions over.
const deadRowTTL = 300 * time.Millisecond

// newCluster starts n instances over one new store, each serving every task as
// an Agent, and the hashing proxy in front of them.
func newCluster(t *testing.T, n int, tasks []reftasks.Task, seed uint64, adjust ...func(i int, cfg *host.Config)) *cluster {
	t.Helper()
	c := &cluster{t: t, client: http.DefaultClient, carrier: proxyTransport}
	c.serve = func(_ string, handler http.Handler) *httptest.Server { return httptest.NewServer(handler) }
	c.start(n, tasks, seed, adjust...)
	return c
}

// newBubbleCluster is newCluster for a synctest bubble. Its network is in
// memory, since the clock of a bubble stands still while a goroutine waits on a
// socket.
func newBubbleCluster(t *testing.T, n int, tasks []reftasks.Task, seed uint64) *cluster {
	t.Helper()
	c := &cluster{t: t}
	c.carrier = memoryNetwork{c}
	c.client = &http.Client{Transport: c.carrier}
	c.serve = func(name string, handler http.Handler) *httptest.Server {
		server := httptest.NewTestServer(t, handler)
		server.Client() // starts it, and sets the URL that all such servers have
		server.URL = "http://" + name
		return server
	}
	c.start(n, tasks, seed)
	return c
}

// memoryNetwork takes each request to the server of a cluster that its host
// names. It refuses the connection to a killed member, as a closed socket does.
type memoryNetwork struct{ c *cluster }

func (m memoryNetwork) RoundTrip(req *http.Request) (*http.Response, error) {
	server := m.c.front
	for _, in := range m.c.instances {
		if in.name != req.URL.Host {
			continue
		}
		if in.killed.Load() {
			return nil, &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}
		}
		server = in.server
	}
	return server.Client().Transport.RoundTrip(req)
}

// start starts the instances and the proxy of a cluster that has its network.
func (c *cluster) start(n int, tasks []reftasks.Task, seed uint64, adjust ...func(i int, cfg *host.Config)) {
	t := c.t
	t.Helper()
	c.backing, c.random = testkit.MemStore(), rand.New(rand.NewPCG(seed, 99))
	var agents []profile.AgentProfile
	for _, task := range tasks {
		agents = append(agents, profile.AgentProfile{Name: task.Name, Model: task.Model, Instruction: task.Instruction, Tools: task.Tools, ToolSets: task.ToolSets, Limits: task.Limits})
	}
	var backends []*backend
	for i := range n {
		in := &member{name: fmt.Sprintf("instance-%d", i), store: &killStore{Records: c.backing.Records, Liveness: c.backing.Liveness}}
		cfg := workload.WithAgents(host.Config{
			Store: in.store.store(), Instance: in.name, Heartbeat: clusterLiveness, StreamPoll: 20 * time.Millisecond,
			Bounds: host.Bounds{Queue: host.QueuePolicyWait},
		}, agents...)
		for _, change := range adjust {
			change(i, &cfg)
		}
		runner, err := host.New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		in.runner = runner
		// The configured name is a label; the store knows the Instance by
		// the name with its per-start suffix.
		in.name = runner.Instance()
		in.server = c.serve(in.name, httpapi.New(runner))
		t.Cleanup(func() {
			in.server.CloseClientConnections()
			in.server.Close()
			_ = runner.Close(context.Background())
		})
		c.instances = append(c.instances, in)
		u, _ := url.Parse(in.server.URL)
		backends = append(backends, &backend{name: in.name, host: u.Host})
	}
	c.proxy = newHashProxy(backends, c.carrier, seed)
	c.front = c.serve("proxy", &httputil.ReverseProxy{
		Rewrite:       func(r *httputil.ProxyRequest) { r.Out.URL.Scheme, r.Out.URL.Host = "http", "backend" },
		Transport:     c.proxy,
		FlushInterval: -1,
	})
	t.Cleanup(c.front.Close)
}

// live returns the instances that are not killed.
func (c *cluster) live() []*member {
	var out []*member
	for _, in := range c.instances {
		if !in.killed.Load() {
			out = append(out, in)
		}
	}
	return out
}

// anyInstance picks a live member at random.
func (c *cluster) anyInstance() *member {
	c.mu.Lock()
	defer c.mu.Unlock()
	live := c.live()
	return live[c.random.IntN(len(live))]
}

// coin decides, at random, between the proxy and a straight request.
func (c *cluster) coin() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.random.IntN(2) == 0
}

// kill makes a member die: its store fails every call, its row is about to
// expire, and its server stops answering. The proxy learns it by the refused
// connection.
func (c *cluster) kill(in *member) {
	c.t.Helper()
	in.killed.Store(true)
	if err := in.store.die(in.name); err != nil {
		c.t.Fatal(err)
	}
	// Stop accepting first, so a request that dials now is refused, as the
	// proxy retries, and not accepted and then reset.
	// [CONTRACT] a server in memory has no Listener, and its network refuses the killed member instead.
	if in.server.Listener != nil {
		_ = in.server.Listener.Close()
	}
	in.server.CloseClientConnections()
	go in.server.Close()
}

// ---- the hashing proxy ------------------------------------------------------

type backend struct {
	name, host string
	down       atomic.Bool
}

type ringPoint struct {
	hash    uint64
	backend *backend
}

// hashProxy is the load balancer the documents describe: a consistent hash on
// the session-id header, one retry on another member after a 503 marked not
// run, and a member whose connection is refused leaves the ring. A request
// whose connection broke after it was sent is not retried: it may have run. A request
// with no header, one that creates a Session, goes to a random member.
type hashProxy struct {
	backends []*backend
	carrier  http.RoundTripper
	ring     []ringPoint
	mu       sync.Mutex
	random   *rand.Rand
	retries  atomic.Int64
	hashed   atomic.Int64
}

// hashOf spreads the points of a member over the whole ring. The names of its
// points differ in the last digits alone, and a hash that mixes these badly, as
// FNV does, leaves a member with nearly no Session or nearly all of them.
func hashOf(s string) uint64 {
	sum := sha256.Sum256([]byte(s))
	return binary.BigEndian.Uint64(sum[:])
}

func newHashProxy(backends []*backend, carrier http.RoundTripper, seed uint64) *hashProxy {
	p := &hashProxy{backends: backends, carrier: carrier, random: rand.New(rand.NewPCG(seed, 5))}
	for _, b := range backends {
		for v := range 64 {
			p.ring = append(p.ring, ringPoint{hash: hashOf(fmt.Sprintf("%s#%d", b.name, v)), backend: b})
		}
	}
	slices.SortFunc(p.ring, func(a, b ringPoint) int { return cmp.Compare(a.hash, b.hash) })
	return p
}

// candidates lists the live instances for a key, the Session's own first.
func (p *hashProxy) candidates(key string) []*backend {
	var out []*backend
	if key == "" {
		p.mu.Lock()
		order := p.random.Perm(len(p.backends))
		p.mu.Unlock()
		for _, i := range order {
			if !p.backends[i].down.Load() {
				out = append(out, p.backends[i])
			}
		}
		return out
	}
	start, _ := slices.BinarySearchFunc(p.ring, hashOf(key), func(point ringPoint, hash uint64) int { return cmp.Compare(point.hash, hash) })
	for i := range p.ring {
		b := p.ring[(start+i)%len(p.ring)].backend
		if !b.down.Load() && !slices.Contains(out, b) {
			out = append(out, b)
		}
	}
	return out
}

// owner returns the member a key hashes to, for the test to check.
func (p *hashProxy) owner(key string) string {
	if c := p.candidates(key); len(c) > 0 {
		return c[0].name
	}
	return ""
}

// proxyTransport opens a connection for every request. A pooled connection to
// a member that was just killed looks alive until the next write fails, and
// that failure comes after the request may have been sent, so it is not
// retried; a new connection is refused instead, which the proxy retries.
var proxyTransport = &http.Transport{DisableKeepAlives: true}

// RoundTrip sends a request to the member its session-id hashes to, and once
// more to the next one when the first is gone or refused it as not run.
func (p *hashProxy) RoundTrip(req *http.Request) (*http.Response, error) {
	var body []byte
	if req.Body != nil {
		body, _ = io.ReadAll(req.Body)
		_ = req.Body.Close()
	}
	key := strings.TrimSpace(req.Header.Get(httpapi.SessionIDHeader))
	if key != "" {
		p.hashed.Add(1)
	}
	var lastErr error
	tries := 0
	for _, b := range p.candidates(key) {
		if tries == 2 {
			break
		}
		tries++
		out := req.Clone(req.Context())
		out.URL.Scheme, out.URL.Host = "http", b.host
		out.Body = io.NopCloser(bytes.NewReader(body))
		out.ContentLength = int64(len(body))
		resp, err := p.carrier.RoundTrip(out)
		if err != nil {
			var opErr *net.OpError
			if req.Context().Err() != nil || !errors.As(err, &opErr) || opErr.Op != "dial" {
				// The connection broke after the request may have been
				// sent: it may have run, so it is not sent again.
				return nil, err
			}
			// Refused before anything was sent: the member is gone.
			b.down.Store(true)
			lastErr = err
			p.retries.Add(1)
			continue
		}
		if resp.StatusCode == http.StatusServiceUnavailable && resp.Header.Get(httpapi.NotRunHeader) == "true" && tries == 1 {
			_ = resp.Body.Close()
			p.retries.Add(1)
			continue
		}
		return resp, nil
	}
	if lastErr == nil {
		lastErr = errors.New("no instance can take the request")
	}
	return nil, lastErr
}

// ---- the client -------------------------------------------------------------

type reply struct {
	status int
	header http.Header
	body   []byte
}

// clusterCall is one request of a client of the cluster, with the Session it is about.
type clusterCall struct {
	method    string
	path      string
	body      any
	sessionID string
}

// clusterSend makes one request, to the proxy or straight to a member.
func clusterSend(t *testing.T, base string, call clusterCall) reply {
	t.Helper()
	return clusterSendBy(t, http.DefaultClient, base, call)
}

// clusterSendBy is clusterSend through client.
func clusterSendBy(t *testing.T, client *http.Client, base string, call clusterCall) reply {
	t.Helper()
	var raw []byte
	if call.body != nil {
		raw, _ = json.Marshal(call.body)
	}
	req, err := http.NewRequest(call.method, base+call.path, bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if call.sessionID != "" {
		req.Header.Set(httpapi.SessionIDHeader, call.sessionID)
	}
	resp, err := client.Do(req)
	if err != nil {
		return reply{status: 0, body: []byte(err.Error())}
	}
	defer func() { _ = resp.Body.Close() }()
	data, _ := io.ReadAll(resp.Body)
	return reply{status: resp.StatusCode, header: resp.Header, body: data}
}

// prompt sends one prompt of a Session, through the proxy or straight to a
// random live member.
func (c *cluster) prompt(sessionID, text string) reply {
	base := c.front.URL
	if !c.coin() {
		base = c.anyInstance().server.URL
	}
	return clusterSendBy(c.t, c.client, base, clusterCall{http.MethodPost, "/v1/sessions/" + sessionID + "/runs", map[string]any{"prompt": text}, sessionID})
}

// create makes a Session for a task. A task with a history is created on an
// member directly, since HTTP creates only empty Sessions; the others
// through the proxy, which sends the request to a random member.
func (c *cluster) create(task reftasks.Task) string {
	c.t.Helper()
	if len(task.History) > 0 {
		s, err := c.anyInstance().runner.CreateSession(context.Background(), host.CreateSessionRequest{Agent: task.Name, Messages: task.History})
		if err != nil {
			c.t.Fatal(err)
		}
		return s.ID
	}
	r := clusterSendBy(c.t, c.client, c.front.URL, clusterCall{http.MethodPost, "/v1/sessions", map[string]any{"agent": task.Name}, ""})
	id := r.header.Get(httpapi.SessionIDHeader)
	if r.status != http.StatusCreated || id == "" {
		c.t.Fatalf("create = %d %s", r.status, r.body)
	}
	return id
}
