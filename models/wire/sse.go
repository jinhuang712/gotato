package wire

import (
	"bufio"
	"strings"
)

// The most that one line and one event of a stream may hold.
//
// [LIVENESS] a line or an event that never ends would grow the buffer without bound.
const (
	maxSSELineBytes  = 1 << 20
	maxSSEEventBytes = 4 << 20
)

// readSSEEvent reads one event: its "event:" name and its data: lines joined
// by a newline. A line or an event over its size limit is a protocol failure;
// any other error is the reader's, and says that the body ended or was cut off,
// before the blank line that completes the event. Lines of any other field, and
// comments, are dropped, and an event with no data line is not one.
func readSSEEvent(reader *bufio.Reader) (SSEEvent, error) {
	var event sseLines
	for {
		line, err := readSSELine(reader)
		if err != nil {
			return SSEEvent{}, err
		}
		if line != "" {
			if err := event.take(line); err != nil {
				return SSEEvent{}, err
			}
			continue
		}
		if len(event.data) > 0 {
			return SSEEvent{Name: event.name, Data: strings.Join(event.data, "\n")}, nil
		}
		event = sseLines{}
	}
}

// readSSELine reads one line, without the newline and the carriage return that
// end it.
func readSSELine(reader *bufio.Reader) (string, error) {
	var line []byte
	for {
		b, err := reader.ReadByte()
		if err != nil {
			return "", err
		}
		if b == '\n' {
			return strings.TrimSuffix(string(line), "\r"), nil
		}
		line = append(line, b)
		if len(line) > maxSSELineBytes {
			return "", protocolFailure("SSE line exceeds %d bytes", maxSSELineBytes)
		}
	}
}

// sseLines is the event being read: its name, its data lines, and how many
// bytes those hold.
type sseLines struct {
	name  string
	data  []string
	bytes int
}

// take adds one line of the event, dropping one of a field that is neither data
// nor the name.
func (e *sseLines) take(line string) error {
	if name, ok := strings.CutPrefix(line, "event:"); ok {
		e.name = strings.TrimSpace(name)
	}
	data, ok := strings.CutPrefix(line, "data:")
	if !ok {
		return nil
	}
	data = strings.TrimSpace(data)
	if e.bytes += len(data); e.bytes > maxSSEEventBytes {
		return protocolFailure("SSE event exceeds %d bytes", maxSSEEventBytes)
	}
	e.data = append(e.data, data)
	return nil
}
