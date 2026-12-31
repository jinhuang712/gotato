package contract

import "time"

// Schedule kinds.
const (
	ScheduleKindOnce     = "once"
	ScheduleKindInterval = "interval"
	ScheduleKindCron     = "cron"
)

// ScheduleInfo describes one delayed or recurring scheduled spawn.
type ScheduleInfo struct {
	ID            string    `json:"id"`
	Kind          string    `json:"kind"`
	Expr          string    `json:"expr"`
	Title         string    `json:"title,omitempty"`
	Prompt        string    `json:"prompt"`
	Mode          string    `json:"mode"`
	Context       string    `json:"context,omitempty"`
	ParentSession string    `json:"parent_session,omitempty"`
	Workspace     string    `json:"workspace,omitempty"`
	Model         string    `json:"model,omitempty"`
	Effort        string    `json:"effort,omitempty"`
	Output        string    `json:"output,omitempty"`
	Locked        bool      `json:"locked,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	NextRunAt     time.Time `json:"next_run_at,omitzero"`
	LastRunAt     time.Time `json:"last_run_at,omitzero"`
	LastSessionID string    `json:"last_session_id,omitempty"`
	LastStatus    string    `json:"last_status,omitempty"`
	RunCount      int       `json:"run_count"`
	Enabled       bool      `json:"enabled"`
}

// ScheduleList is the answer of GET RouteSchedules, newest first.
type ScheduleList struct {
	Schedules []ScheduleInfo `json:"schedules"`
}
