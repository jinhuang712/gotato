package harness

import (
	"net/http"

	"github.com/jinhuang712/gotato/harness/contract"
)

// serveList answers GET RouteSchedules.
func (s *scheduler) serveList(w http.ResponseWriter, _ *http.Request) {
	items, err := s.list()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, contract.ScheduleList{Schedules: items})
}

// serveDelete answers DELETE RouteSchedule.
func (s *scheduler) serveDelete(w http.ResponseWriter, r *http.Request) {
	if err := s.cancel(r.PathValue("id")); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
