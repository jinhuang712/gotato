package client

import (
	"context"
	"net/http"
	"strconv"

	"github.com/jinhuang712/gotato/harness/contract"
)

// Tasks returns the background tasks, newest first.
func (c *Client) Tasks(ctx context.Context) ([]contract.TaskInfo, error) {
	out, err := c.ask[contract.TaskList](ctx, http.MethodGet, contract.RouteTasks, nil)
	return out.Tasks, err
}

// StopTask stops the background task id.
func (c *Client) StopTask(ctx context.Context, id string) error {
	return c.call(ctx, http.MethodPost, pathOf(contract.RouteStopTask, id), nil)
}

// TaskOutput returns what the background task id wrote, from the byte from on,
// or from as far back from the end as a negative from says. The answer covers
// at most limit bytes, or contract.MaxTaskOutputBytes with limit 0; the output goes
// on at its Next. It fails with contract.CodeOutputGone when the log was
// removed.
func (c *Client) TaskOutput(ctx context.Context, id string, from int64, limit int) (contract.TaskOutput, error) {
	most := ""
	if limit != 0 {
		most = strconv.Itoa(limit)
	}
	query := given("from", strconv.FormatInt(from, 10), "max", most)
	return c.ask[contract.TaskOutput](ctx, http.MethodGet, withQuery(pathOf(contract.RouteTaskOutput, id), query), nil)
}

// Helpers returns the helpers the Session spawned, the oldest first, with what
// each used.
func (c *Client) Helpers(ctx context.Context, session string) ([]contract.Helper, error) {
	out, err := c.ask[contract.HelperList](ctx, http.MethodGet, pathOf(contract.RouteHelpers, session), nil)
	return out.Helpers, err
}

// Schedules returns the active and recorded schedules, newest first.
func (c *Client) Schedules(ctx context.Context) ([]contract.ScheduleInfo, error) {
	out, err := c.ask[contract.ScheduleList](ctx, http.MethodGet, contract.RouteSchedules, nil)
	return out.Schedules, err
}

// DeleteSchedule cancels and removes the schedule id.
func (c *Client) DeleteSchedule(ctx context.Context, id string) error {
	return c.call(ctx, http.MethodDelete, pathOf(contract.RouteSchedule, id), nil)
}
