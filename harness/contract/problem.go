package contract

// Problem is what is wrong with a file or a folder that the Daemon reads. It goes
// on without it.
type Problem struct {
	// Path is the file or the folder, in full. It is empty when the problem is
	// of none.
	Path string `json:"path,omitempty"`
	// Why says what is wrong, and does not name Path again.
	Why string `json:"why"`
}

// String is the problem in one line: its path, a colon, and why.
func (p Problem) String() string {
	if p.Path == "" {
		return p.Why
	}
	return p.Path + ": " + p.Why
}
