package harness

import (
	"net/http"
	"testing"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/internal/testkit"
	"github.com/jinhuang712/gotato/models"
)

// RouteTaskOutput reads the range of its query, holds it under the cap, and
// answers each failure with its own status and code.
func TestTaskOutputRoute(t *testing.T) {
	t.Parallel()
	type asked struct {
		id    string
		from  int64
		limit int
	}
	var got asked
	tasks := &fakeTasks{output: func(id string, from int64, limit int) (contract.TaskOutput, error) {
		got = asked{id, from, limit}
		switch id {
		case "gone":
			return contract.TaskOutput{}, models.ErrorOf(contract.CodeOutputGone, "gone")
		case "unavailable":
			return contract.TaskOutput{}, &models.RuntimeError{Code: contract.CodeOutputUnavailable, Message: "unavailable", NotRun: true}
		case "none":
			return contract.TaskOutput{}, models.ErrorOf(models.CodeNotFound, "none")
		}
		return contract.TaskOutput{Text: "hi", From: 1, Next: 3, Size: 3, ExitCode: 2}, nil
	}}
	r := newRig(t, testkit.NewFakeModel(), func(cfg *testConfig) { cfg.Tasks = tasks })
	for _, c := range []struct {
		id, query string
		status    int
		code      string
		want      asked
	}{
		{"t1", "", http.StatusOK, "", asked{"t1", 0, contract.MaxTaskOutputBytes}},
		{"t1", "?from=-4096&max=10", http.StatusOK, "", asked{"t1", -4096, 10}},
		{"t1", "?from=7&max=99999999", http.StatusOK, "", asked{"t1", 7, contract.MaxTaskOutputBytes}},
		{"../t1", "", http.StatusOK, "", asked{"../t1", 0, contract.MaxTaskOutputBytes}},
		{"t1", "?from=x", http.StatusBadRequest, "invalid_argument", asked{}},
		{"t1", "?max=3", http.StatusBadRequest, "invalid_argument", asked{}},
		{"none", "", http.StatusNotFound, "not_found", asked{"none", 0, contract.MaxTaskOutputBytes}},
		{"gone", "", http.StatusGone, contract.CodeOutputGone, asked{"gone", 0, contract.MaxTaskOutputBytes}},
		{"unavailable", "", http.StatusNotImplemented, contract.CodeOutputUnavailable, asked{"unavailable", 0, contract.MaxTaskOutputBytes}},
	} {
		got = asked{}
		var body struct {
			contract.TaskOutput
			errorBody
		}
		status := r.do(http.MethodGet, routeOf(contract.RouteTaskOutput, c.id)+c.query, nil, &body)
		if status != c.status || body.Code != c.code || got != c.want {
			t.Errorf("%s%s: %d %q, asked %+v; want %d %q, %+v", c.id, c.query, status, body.Code, got, c.status, c.code, c.want)
		}
		if status == http.StatusOK && (body.Text != "hi" || body.Next != 3 || body.ExitCode != 2) {
			t.Errorf("%s: answer %+v", c.id, body)
		}
	}
}
