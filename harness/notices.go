package harness

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
	"github.com/jinhuang712/gotato/runtime/host"
)

// keepAliveEvery is how often an idle events stream sends a comment.
const keepAliveEvery = 15 * time.Second

// events answers GET RouteEvents with a stream of notices.
func (h *Harness) events(w http.ResponseWriter, r *http.Request) {
	if _, ok := w.(http.Flusher); !ok {
		writeError(w, models.ErrorOf(models.CodeNotSupported, "harness: the connection cannot stream"))
		return
	}
	client, ok := h.hub.join()
	if !ok {
		writeError(w, host.ErrDraining)
		return
	}
	defer h.hub.leave(client)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	if !flushSSE(rc) {
		return
	}
	h.streamNotices(w, rc, r, client)
}

func (h *Harness) streamNotices(w http.ResponseWriter, rc *http.ResponseController, r *http.Request, client *noticeClient) {
	keepAlive := time.NewTicker(keepAliveEvery)
	defer keepAlive.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case _, open := <-client.wake:
			kinds, alive := client.drain()
			if !writeNoticeFrames(w, rc, kinds) || (!open && !alive) {
				return
			}
		case <-keepAlive.C:
			if !writeAndFlushSSE(w, rc, []byte(": keepalive\n\n")) {
				return
			}
		}
	}
}

func writeNoticeFrames(w http.ResponseWriter, rc *http.ResponseController, kinds []string) bool {
	for _, kind := range kinds {
		data, err := json.Marshal(contract.Notice{Kind: kind})
		if err != nil {
			return false
		}
		frame := fmt.Appendf(nil, "event: %s\ndata: %s\n\n", kind, data)
		if !writeAndFlushSSE(w, rc, frame) {
			return false
		}
	}
	return true
}
