package harness

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	// contentTypeSSE is the content type of a stream.
	contentTypeSSE = "text/event-stream"
	// sseWriteTimeout bounds flushing one SSE frame to a downstream client.
	sseWriteTimeout = 30 * time.Second
	// maxSSEFrameBytes caps one forwarded SSE frame to protect memory while
	// accommodating large valid events such as SessionRewound transcripts.
	maxSSEFrameBytes = 64 << 20
	// maxRetainedFrameBytes releases oversized SSE frame buffers after flushing.
	maxRetainedFrameBytes = 64 << 10
)

// isStream reports whether the headers of an answer say that it is a stream.
func isStream(header http.Header) bool {
	return strings.HasPrefix(header.Get("Content-Type"), contentTypeSSE)
}

// sseFrame is one frame of a stream, whose data is value as JSON.
func sseFrame(event string, value any) ([]byte, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("harness: write a frame %q: %w", event, err)
	}
	return fmt.Appendf(nil, "event: %s\ndata: %s\n\n", event, data), nil
}

// passFrames passes a stream on frame by frame, until the stream or w ends.
// [CONTRACT] a stream that moves ends between two frames, so the advice that follows is read as a frame of its own.
func passFrames(w http.ResponseWriter, stream io.Reader) {
	rc := http.NewResponseController(w)
	if !flushSSE(rc) {
		return
	}
	lines := bufio.NewReader(stream)
	var frame []byte
	for {
		line, err := readBoundedLine(lines, maxSSEFrameBytes-len(frame))
		if err != nil {
			return
		}
		frame = append(frame, line...)
		if len(bytes.TrimSpace(line)) > 0 {
			continue
		}
		if !writeAndFlushSSE(w, rc, frame) {
			return
		}
		if cap(frame) > maxRetainedFrameBytes {
			frame = nil
		} else {
			frame = frame[:0]
		}
	}
}

// readBoundedLine reads one line of at most limit bytes.
// [LIVENESS] a peer that sends a line without an end ends its stream, and does not fill the memory.
func readBoundedLine(r *bufio.Reader, limit int) ([]byte, error) {
	var line []byte
	for {
		frag, err := r.ReadSlice('\n')
		if len(line)+len(frag) > limit {
			return nil, errors.New("harness: sse frame exceeds maximum size")
		}
		line = append(line, frag...)
		if err == nil {
			return line, nil
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return nil, err
		}
	}
}

func setWriteDeadline(rc *http.ResponseController, d time.Duration) {
	_ = rc.SetWriteDeadline(time.Now().Add(d))
}

func flushSSE(rc *http.ResponseController) bool {
	setWriteDeadline(rc, sseWriteTimeout)
	err := rc.Flush()
	_ = rc.SetWriteDeadline(time.Time{})
	return err == nil || errors.Is(err, http.ErrNotSupported)
}

func writeAndFlushSSE(w http.ResponseWriter, rc *http.ResponseController, data []byte) bool {
	setWriteDeadline(rc, sseWriteTimeout)
	if _, err := w.Write(data); err != nil {
		return false
	}
	return flushSSE(rc)
}
