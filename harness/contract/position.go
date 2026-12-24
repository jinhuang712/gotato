package contract

// The classes of an Event that a Client meets. They stand here because the
// contract imports no runtime.
const (
	classStored = "stored"
	// classUnknown is the class of an Event whose kind the Client does not
	// know: its JSON does not say whether it is stored.
	classUnknown = ""
)

// Advance is the number of the last stored Event that a reader of a Session
// has, once it read an Event of this class and number after the stored Event
// at. again reports that the Event is a stored one that the reader has.
//
// A stored Event has a number of its own, and one that is only sent repeats the
// number before it. So an Event of a kind that the reader does not know, which
// a newer Daemon may send, is stored when its number is a new one.
func Advance[Class ~string](at uint64, class Class, number uint64) (now uint64, again bool) {
	switch {
	case class != classStored && class != classUnknown, number == 0:
		return at, false
	case number > at:
		return number, false
	default:
		return at, class == classStored
	}
}
