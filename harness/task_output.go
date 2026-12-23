package harness

import (
	"net/http"
	"strconv"
	"unicode/utf8"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// errOutputRange answers a "from" or a "max" of RouteTaskOutput that is wrong.
var errOutputRange = models.ErrorOf(models.CodeInvalidArgument, "harness: from is a byte offset, and max a number of bytes, 4 or more")

// taskOutput answers GET RouteTaskOutput, for a task of this Daemon or of
// another one of the desk.
func (h *Harness) taskOutput(w http.ResponseWriter, r *http.Request) {
	from, limit, err := outputRange(r)
	if err != nil {
		writeError(w, err)
		return
	}
	id := r.PathValue("id")
	var out contract.TaskOutput
	err = errNoTask
	if h.cfg.Tasks != nil {
		out, err = h.cfg.Tasks.TaskOutput(r.Context(), id, from, limit)
	}
	if isNotFound(err) && !isForwarded(r) {
		out, err = h.taskOutputElsewhere(r.Context(), routeOf(contract.RouteTaskOutput, id)+"?"+r.URL.RawQuery)
	}
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// outputRange reads the range that a request asks of a task's output.
func outputRange(r *http.Request) (from int64, limit int, err error) {
	query := r.URL.Query()
	limit = contract.MaxTaskOutputBytes
	if text := query.Get("from"); text != "" {
		if from, err = strconv.ParseInt(text, 10, 64); err != nil {
			return 0, 0, errOutputRange
		}
	}
	if text := query.Get("max"); text != "" {
		// [LIVENESS] a range too small for one rune would never move on.
		if limit, err = strconv.Atoi(text); err != nil || limit < utf8.UTFMax {
			return 0, 0, errOutputRange
		}
	}
	return from, min(limit, contract.MaxTaskOutputBytes), nil
}
