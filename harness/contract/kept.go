package contract

import "fmt"

// KeptFile is a file that a tool saved for a Session, since its result has no
// room for all of it.
type KeptFile struct {
	// Ref is how the model names the file.
	Ref string
	// CommandsOnly is set when commands alone reach the file, and read does not.
	CommandsOnly bool
}

// ReadOn says how the model reads the file on from a line, 1 for the first.
func (f KeptFile) ReadOn(line int) string {
	if f.CommandsOnly {
		return fmt.Sprintf("Read on with bash, for example: tail -n +%d %s", line, f.Ref)
	}
	return fmt.Sprintf("Read on with read, offset=%d, path %s", line, f.Ref)
}

// ReadLines says how the model reads the lines from and to of the file, and
// those between. The text that holds it names the file.
func (f KeptFile) ReadLines(from, to int) string {
	if f.CommandsOnly {
		return fmt.Sprintf("Read them with bash, for example: sed -n '%d,%dp' on that file.", from, to)
	}
	return fmt.Sprintf("Read them with read, offset=%d and limit=%d.", from, to-from+1)
}
