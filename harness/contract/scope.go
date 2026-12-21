package contract

// RouteSessionWorkspace answers POST (SetSessionWorkspace) with the updated
// SessionInfo once the Session's bound folder or named Workspace is assigned,
// switched, or detached between Runs. Refused with 409 busy while a Run or
// follow-on admission is in flight.
const RouteSessionWorkspace = "/daemon/v1/sessions/{id}/workspace"

// SetSessionWorkspace is the body of POST RouteSessionWorkspace.
// Exactly one of Workspace (non-empty path/identifier) or Detach (true) must
// be set so an empty JSON body can never accidentally detach a Session.
type SetSessionWorkspace struct {
	Workspace string `json:"workspace,omitempty"`
	Detach    bool   `json:"detach,omitempty"`
}
