package wiretest

import (
	"encoding/json"
	"net/http"
	"time"
)

// exchange is one request the Server handles, and its answer.
type exchange struct {
	server  *Server
	wire    wire
	out     *sseWriter
	request *http.Request
	// record is what Requests returns of the request. Another request may read
	// it at any time, so it changes only through note.
	record *Request
	// parsed is the request, quirks what its last user text switches on, and
	// prompt the rest of that text, once accept has read them.
	parsed *parsed
	quirks *quirks
	prompt string
}

// begin records the request, with its body decoded.
func (g *Server) begin(wire wire, w http.ResponseWriter, r *http.Request, body []byte) *exchange {
	record := &Request{API: wire.api(), Method: r.Method, Path: r.URL.Path, Header: r.Header.Clone(), Body: body, Quirks: map[string]string{}}
	var decoded map[string]any
	if json.Unmarshal(body, &decoded) == nil {
		record.JSON = decoded
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.requests = append(g.requests, record)
	return &exchange{server: g, wire: wire, out: newSSE(w), request: r, record: record}
}

// note changes the record.
func (x *exchange) note(change func(record *Request)) {
	x.server.mu.Lock()
	defer x.server.mu.Unlock()
	change(x.record)
}

// finish records the status and the outcome. A later outcome replaces it.
func (x *exchange) finish(status int, outcome string) {
	x.note(func(record *Request) { record.Status, record.Outcome = status, outcome })
}

// refuse answers with the provider's error.
func (x *exchange) refuse(e *apiError) {
	x.finish(e.status, "refused")
	writeJSON(x.out.w, e.status, e.body)
}

// settle records the outcome "error" when none was set. A panic is a cut
// connection (http.ErrAbortHandler), whose outcome was set before it.
func (x *exchange) settle() {
	x.note(func(record *Request) {
		if record.Outcome == "" {
			record.Outcome = "error"
		}
	})
}

// accept reads the request and its quirks, and returns the refusal of what
// the provider refuses before it counts the request's size.
func (x *exchange) accept() *apiError {
	if x.request.Method != http.MethodPost {
		return &apiError{status: http.StatusMethodNotAllowed, body: x.wire.invalid("fakemodel: POST only").body}
	}
	if e := x.wire.authorize(x.request.Header); e != nil {
		return e
	}
	parsed, refusal := x.wire.parse(x.record)
	if refusal != nil {
		return refusal
	}
	quirks, text, err := extractQuirks(parsed, x.wire.api())
	x.note(func(record *Request) {
		record.MidSystem = parsed.midSystem
		if err == nil {
			record.Quirks, record.UserText = quirks.byName, text
		}
	})
	if err != nil {
		return x.wire.invalid(err.Error())
	}
	x.parsed, x.quirks, x.prompt = parsed, quirks, text
	return x.allowed()
}

// allowed returns the refusal of a request that does not stream, that drops
// the reasoning the reasoning quirk asks to be replayed, or that asks for
// too many output tokens.
func (x *exchange) allowed() *apiError {
	if !x.parsed.stream {
		return x.wire.invalid("fakemodel: only streamed requests are served; set stream to true")
	}
	if x.quirks.has(quirkReasoning) {
		if e := x.wire.validateReasoning(); e != nil {
			return e
		}
	}
	if x.parsed.maxOutput > x.server.maxOutput {
		return x.wire.tooManyOutputTokens(x.parsed.maxOutput, x.server.maxOutput)
	}
	return nil
}

// tokens is the request's estimated size, past the window when the
// overflow quirk plays.
func (x *exchange) tokens() int {
	tokens := len(x.record.Body)/bytesPerToken + 1
	if x.quirks.has(quirkOverflow) && (!x.quirks.flag(quirkOverflow, flagOnce) || x.firstTime(quirkOverflow)) {
		tokens = max(tokens, x.server.window+x.server.window/20+1)
	}
	return tokens
}

// refuseTooLong refuses the request as too long, after the delay quirk.
func (x *exchange) refuseTooLong(tokens int) {
	if x.wait() {
		x.refuse(x.wire.tooLong(tokens, x.server.window))
	}
}

// reply streams the model's answer, after the delay quirk. What ends the
// stream early records its own outcome over the "ok".
func (x *exchange) reply(tokens int) {
	x.out.start()
	if x.wait() {
		x.finish(http.StatusOK, "ok")
		x.wire.stream(x, x.answer(tokens))
	}
}

// wait plays the delay quirk, and reports false when the client went away
// first.
func (x *exchange) wait() bool {
	timer := time.NewTimer(x.quirks.delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-x.request.Context().Done():
		x.finish(0, "error")
		return false
	}
}

// play streams s in the chunks of part, each one through send, and after the
// first one plays the quirks that act mid-stream: the overflow, which
// overflow writes and which ends the stream (play then reports false), and
// the cut of part.
func (x *exchange) play(part chunked, s string, send func(string), overflow func()) bool {
	for n, chunk := range chunks(s, part.size()) {
		send(chunk)
		if n > 0 {
			continue
		}
		if x.quirks.has(quirkOverflowMidstream) {
			x.finish(http.StatusOK, "overflow-midstream")
			overflow()
			return false
		}
		if x.quirks.has(string(part)) && x.firstTime(string(part)) {
			x.finish(http.StatusOK, "cut")
			x.out.flush()
			// The connection closes without the end of the stream.
			panic(http.ErrAbortHandler)
		}
	}
	return true
}

// firstTime reports whether the conversation meets a quirk for the first time,
// and counts it.
func (x *exchange) firstTime(quirk string) bool {
	x.server.mu.Lock()
	defer x.server.mu.Unlock()
	key := x.quirks.key + "|" + quirk
	met := x.server.met[key]
	x.server.met[key] = true
	return !met
}
