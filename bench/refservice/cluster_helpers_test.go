package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	httpapi "github.com/jinhuang712/gotato/adapters/http"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/models/wiretest"
)

const (
	// patience bounds every wait of a scenario. It is past the Liveness TTL of
	// 10 seconds, which a takeover waits for.
	patience = 30 * time.Second
	// pollEvery is the pause between two looks at a condition, and between two
	// tries of the balancer.
	pollEvery = 10 * time.Millisecond
	// holdWord in a prompt makes the model hold its reply until the test
	// releases it.
	holdWord = "hold"
)

// client is a service's client: every request it sends ends within patience.
var client = &http.Client{Timeout: patience}

// cluster is what the Instances of one scenario share: the binary, the store
// directory and the model.
type cluster struct {
	t     *testing.T
	bin   string
	store string
	model *holdingModel
	// endpoint is the model's address.
	endpoint string
}

func newCluster(t *testing.T, bin string) *cluster {
	t.Helper()
	model := &holdingModel{provider: wiretest.New(), held: make(chan chan struct{})}
	server := httptest.NewServer(model)
	t.Cleanup(server.Close)
	return &cluster{t: t, bin: bin, store: t.TempDir(), model: model, endpoint: server.URL + "/v1/chat/completions"}
}

// instance is one process of the service.
type instance struct {
	cmd *exec.Cmd
	url string
	// gone is closed once the process has exited, and exit is then its error.
	gone chan struct{}
	exit error
}

// start starts an Instance and returns once it listens.
func (c *cluster) start() *instance {
	c.t.Helper()
	cmd := exec.Command(c.bin, "-store", c.store, "-endpoint", c.endpoint)
	cmd.Stderr = c.t.Output()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		c.t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		c.t.Fatal(err)
	}
	line, readErr := bufio.NewReader(stdout).ReadString('\n')
	in := &instance{cmd: cmd, gone: make(chan struct{})}
	go func() {
		in.exit = cmd.Wait()
		close(in.gone)
	}()
	c.t.Cleanup(func() {
		_ = cmd.Process.Kill()
		<-in.gone
	})
	addr, ok := strings.CutPrefix(strings.TrimSpace(line), "listening ")
	if !ok {
		c.t.Fatalf("the first line of the service is %q (%v)", line, readErr)
	}
	in.url = "http://" + addr
	return in
}

// readiness is the status of the Instance's readiness probe, or 0 when it does
// not answer.
func (in *instance) readiness() int {
	resp, err := client.Get(in.url + "/readyz")
	if err != nil {
		return 0
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

// holdingModel is the fake provider, and holds the reply to a prompt with
// holdWord, so that a test knows a Run is in flight.
type holdingModel struct {
	provider http.Handler
	// held receives, for each held call, the channel that releases it when
	// closed.
	held chan chan struct{}
}

// ServeHTTP implements http.Handler.
func (m *holdingModel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	if holds(body) && !m.hold(r.Context()) {
		return
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	// The provider refuses a call without a key, and the service sends none.
	r.Header.Set("Authorization", "Bearer test")
	m.provider.ServeHTTP(w, r)
}

// hold waits for the test to release the call, and reports false when the
// caller went away first.
func (m *holdingModel) hold(ctx context.Context) bool {
	release := make(chan struct{})
	select {
	case m.held <- release:
	case <-ctx.Done():
		return false
	}
	select {
	case <-release:
		return true
	case <-ctx.Done():
		return false
	}
}

// holds reports whether the last message of a model request has holdWord.
func holds(body []byte) bool {
	var request struct {
		Messages []json.RawMessage `json:"messages"`
	}
	if json.Unmarshal(body, &request) != nil || len(request.Messages) == 0 {
		return false
	}
	return bytes.Contains(request.Messages[len(request.Messages)-1], []byte(holdWord))
}

// heldRun is a Run whose model call the test holds.
type heldRun struct {
	release chan struct{}
	answer  chan error
}

// startHeld sends a prompt with holdWord to one Instance, and returns once its
// Run waits for the model.
func (c *cluster) startHeld(in *instance, session, prompt string) heldRun {
	c.t.Helper()
	answer := make(chan error, 1)
	go func() { answer <- ask(in.url, session, prompt) }()
	select {
	case release := <-c.model.held:
		return heldRun{release: release, answer: answer}
	case err := <-answer:
		c.t.Fatalf("the held prompt was answered before its model call: %v", err)
	case <-time.After(patience):
		c.t.Fatal("the held prompt did not reach the model")
	}
	return heldRun{}
}

// balancer is a load balancer over the Instances. It takes them in turn, skips
// one whose readiness probe is not 200, and sends a request again only when the
// HTTP contract says it is safe and worth it: the answer is marked both not run
// and retryable, or no connection was made.
type balancer struct {
	mu       sync.Mutex
	backends []*backend
	next     int
	// refusals are the codes of the answers it did not pass on.
	refusals []string
}

// backend is an Instance behind the balancer.
type backend struct {
	*instance

	// inFlight counts the requests the balancer is trying on the Instance, from
	// before it reads the readiness, and served those it passed on.
	inFlight, served int
}

// balance starts a balancer over the Instances, and returns it with its URL.
func (c *cluster) balance(instances ...*instance) (*balancer, string) {
	b := &balancer{}
	for _, in := range instances {
		b.backends = append(b.backends, &backend{instance: in})
	}
	server := httptest.NewServer(b)
	c.t.Cleanup(server.Close)
	return b, server.URL
}

// replace puts a new Instance in the place of backend i.
func (b *balancer) replace(i int, in *instance) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.backends[i] = &backend{instance: in}
}

// counts returns the requests in flight and served of backend i.
func (b *balancer) counts(i int) (inFlight, served int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.backends[i].inFlight, b.backends[i].served
}

// refused returns the codes of the answers the balancer did not pass on.
func (b *balancer) refused() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.refusals...)
}

// ServeHTTP implements http.Handler.
func (b *balancer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	for r.Context().Err() == nil {
		if b.try(w, r, body) {
			return
		}
		time.Sleep(pollEvery)
	}
}

// try sends the request to the next Instance, and reports whether it answered
// the client.
func (b *balancer) try(w http.ResponseWriter, r *http.Request, body []byte) bool {
	target := b.take()
	defer b.done(target)
	if target.readiness() != http.StatusOK {
		return false
	}
	request, err := http.NewRequestWithContext(r.Context(), r.Method, target.url+r.URL.Path, bytes.NewReader(body))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return true
	}
	resp, err := client.Do(request)
	if err != nil {
		if notConnected(err) {
			return false
		}
		// The request may have run, so it is not sent again.
		http.Error(w, err.Error(), http.StatusBadGateway)
		return true
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.Header.Get(httpapi.NotRunHeader) == "true" && resp.Header.Get(httpapi.RetryableHeader) == "true" {
		b.refuse(resp.Body)
		return false
	}
	defer b.countServed(target)
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
	return true
}

func (b *balancer) take() *backend {
	b.mu.Lock()
	defer b.mu.Unlock()
	target := b.backends[b.next%len(b.backends)]
	b.next++
	target.inFlight++
	return target
}

func (b *balancer) done(target *backend) {
	b.mu.Lock()
	defer b.mu.Unlock()
	target.inFlight--
}

// countServed counts a request that target answered.
func (b *balancer) countServed(target *backend) {
	b.mu.Lock()
	defer b.mu.Unlock()
	target.served++
}

// refuse keeps the code of an answer that is not passed on.
func (b *balancer) refuse(body io.Reader) {
	var refusal struct {
		Code string `json:"code"`
	}
	_ = json.NewDecoder(body).Decode(&refusal)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.refusals = append(b.refusals, refusal.Code)
}

// notConnected reports whether the request failed before a connection was made.
func notConnected(err error) bool {
	op, ok := errors.AsType[*net.OpError](err)
	return ok && op.Op == "dial"
}

// call sends a request and decodes its answer into out. An answer that is not a
// success is an error with its status and body.
func call(method, url string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	request, err := http.NewRequest(method, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	resp, err := client.Do(request)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("%s %s: %d %s", method, url, resp.StatusCode, data)
	}
	return json.Unmarshal(data, out)
}

// create creates a Session.
func (c *cluster) create(base, session string) {
	c.t.Helper()
	var created struct{}
	if err := call(http.MethodPost, base+"/v1/sessions", map[string]string{"id": session}, &created); err != nil {
		c.t.Fatal(err)
	}
}

// ask sends a prompt and waits for its Run. An answer other than the model's
// reply to this prompt is an error.
func ask(base, session, prompt string) error {
	var run struct {
		FinalText string `json:"final_text"`
		Result    struct {
			Status string `json:"status"`
		} `json:"result"`
	}
	if err := call(http.MethodPost, base+"/v1/sessions/"+session+"/runs", map[string]string{"prompt": prompt}, &run); err != nil {
		return err
	}
	if run.Result.Status != "completed" || run.FinalText != replyTo(prompt) {
		return fmt.Errorf("the prompt %q of %s ended %s with the reply %q", prompt, session, run.Result.Status, run.FinalText)
	}
	return nil
}

// replyTo is the model's reply to a prompt.
func replyTo(prompt string) string { return "fake: " + prompt }

// document is what a scenario reads of a Session's Record over HTTP.
type document struct {
	Messages []models.Message `json:"messages"`
	Runs     []struct {
		Status string `json:"status"`
		Error  string `json:"error"`
	} `json:"runs"`
	Events []struct {
		Kind     string `json:"kind"`
		Instance string `json:"instance"`
		// SourceMessages is, on context_built, how many Messages of the history
		// the Context was built from.
		SourceMessages int `json:"source_messages"`
	} `json:"events"`
}

// read reads a Session's Record.
func (c *cluster) read(base, session string) document {
	c.t.Helper()
	var doc document
	if err := call(http.MethodGet, base+"/v1/sessions/"+session, nil, &doc); err != nil {
		c.t.Fatal(err)
	}
	return doc
}

// history is the Record's Messages, each as its role and text.
func (d document) history() []string {
	var out []string
	for _, message := range d.Messages {
		out = append(out, string(message.Role)+": "+models.TextOf(message))
	}
	return out
}

// writers are the Instances that claimed the Session, one for each Claim.
func (d document) writers() []string {
	var out []string
	for _, event := range d.Events {
		if event.Kind == "session_claimed" {
			out = append(out, event.Instance)
		}
	}
	return out
}

// answered is the history of prompts that each got their one reply.
func answered(prompts ...string) []string {
	var out []string
	for _, prompt := range prompts {
		out = append(out, "user: "+prompt, "assistant: "+replyTo(prompt))
	}
	return out
}

// waitFor waits until the condition holds.
func (c *cluster) waitFor(what string, holds func() bool) {
	c.t.Helper()
	for deadline := time.Now().Add(patience); !holds(); time.Sleep(pollEvery) {
		if time.Now().After(deadline) {
			c.t.Fatalf("waited %s in vain until %s", patience, what)
		}
	}
}
