package http_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/jinhuang712/gotato/core"
)

// frame is one server-sent event, read as it arrives.
type frame struct {
	id, event, retry, data string
	comment                bool
}

// frames reads server-sent events from a body, one at a time.
type frames struct{ scanner *bufio.Scanner }

// next returns the next frame, or an error when the stream ends.
func (f *frames) next() (frame, error) {
	var out frame
	seen := false
	for f.scanner.Scan() {
		line := f.scanner.Text()
		if line == "" {
			if seen {
				return out, nil
			}
			continue
		}
		seen = true
		if strings.HasPrefix(line, ":") {
			out.comment = true
			continue
		}
		field, value, _ := strings.Cut(line, ": ")
		switch field {
		case "id":
			out.id = value
		case "event":
			out.event = value
		case "retry":
			out.retry = value
		case "data":
			out.data = value
		}
	}
	if err := f.scanner.Err(); err != nil {
		return frame{}, err
	}
	return frame{}, io.EOF
}

func newFrames(body io.Reader) *frames {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 1<<20), 1<<24)
	return &frames{scanner: scanner}
}

// readAll reads a whole stream into its frames; a stream that breaks off gives
// none.
func readAll(body io.Reader) []frame {
	stream := newFrames(body)
	var all []frame
	for {
		next, err := stream.next()
		if errors.Is(err, io.EOF) {
			return all
		}
		if err != nil {
			return nil
		}
		all = append(all, next)
	}
}

// openSession opens a Session's stream with a query string and extra headers,
// and gives the cancel that cuts it.
func openSession(t *testing.T, server *httptest.Server, id, query string, headers map[string]string) (*http.Response, *frames, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/v1/sessions/"+id+"/stream"+query, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); _ = resp.Body.Close() })
	return resp, newFrames(resp.Body), cancel
}

// streamStart is the data of the frame that opens a Session's stream.
type streamStart struct {
	SessionID   string `json:"session_id"`
	RecordEpoch string `json:"record_epoch"`
	After       uint64 `json:"after"`
	Head        uint64 `json:"head"`
}

// startOf reads the stream frame that opens a Session's stream.
func startOf(t *testing.T, f *frames) streamStart {
	t.Helper()
	first, err := f.next()
	if err != nil || first.event != "stream" || first.retry == "" {
		t.Fatalf("first frame = %+v, %v; want a stream frame that sets the retry wait", first, err)
	}
	var start streamStart
	if err := json.Unmarshal([]byte(first.data), &start); err != nil {
		t.Fatal(err)
	}
	return start
}

// storedFrame is a stored Event as a stream carries it: the id is its number.
type storedFrame struct {
	number uint64
	kind   string
	data   map[string]any
}

// readStored reads frames until count stored Events came, checks that each has
// its number as the SSE id and that no other frame has one, and returns them.
func readStored(t *testing.T, f *frames, count int) []storedFrame {
	t.Helper()
	var stored []storedFrame
	for len(stored) < count {
		fr, err := f.next()
		if err != nil {
			t.Fatalf("after %d of %d stored Events: %v", len(stored), count, err)
		}
		if fr.comment || fr.event == "" {
			continue
		}
		var data map[string]any
		if err := json.Unmarshal([]byte(fr.data), &data); err != nil {
			t.Fatalf("frame %+v: %v", fr, err)
		}
		if classOfFrame(fr) == core.EventClassStored {
			number, _ := data["number"].(float64)
			if fr.id != strconv.FormatUint(uint64(number), 10) {
				t.Fatalf("a stored Event numbered %v has id %q", number, fr.id)
			}
			stored = append(stored, storedFrame{number: uint64(number), kind: fr.event, data: data})
			continue
		}
		if fr.id != "" {
			t.Fatalf("a %s frame has id %q: only stored Events do", fr.event, fr.id)
		}
	}
	return stored
}

// classOfFrame is the class of the Event a frame carries: its JSON names its
// kind, and the type that kind decodes to states its class.
func classOfFrame(fr frame) core.EventClass {
	event, err := core.UnmarshalEvent([]byte(fr.data))
	if err != nil {
		return ""
	}
	return event.Class()
}
