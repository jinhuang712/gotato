package rules

// Revision is what the caller of a change believes to be on disk. A change that
// starts from something else is ErrConflict.
//
// The zero Revision is AnyRevision.
type Revision struct {
	kind revisionKind
	of   string
}

type revisionKind int

const (
	revisionAny revisionKind = iota
	revisionMissing
	revisionExact
)

var (
	// AnyRevision changes whatever is there.
	AnyRevision = Revision{}
	// NoRevision expects that there is no file yet.
	NoRevision = Revision{kind: revisionMissing}
)

// ExactRevision expects the file whose Rule.Revision is revision.
func ExactRevision(revision string) Revision { return Revision{kind: revisionExact, of: revision} }

// RevisionOf is the Revision that a request or a proposal carries as text: nil is
// any, empty is no file, and all else is the revision of the file.
func RevisionOf(text *string) Revision {
	switch {
	case text == nil:
		return AnyRevision
	case *text == "":
		return NoRevision
	}
	return ExactRevision(*text)
}

// check compares what is on disk with what the caller believes. content is nil
// when there is no file.
func (r Revision) check(content *string) error {
	switch {
	case r.kind == revisionAny:
		return nil
	case r.kind == revisionMissing && content != nil:
		return conflict("rule already exists")
	case r.kind == revisionExact && content == nil:
		return conflict("rule no longer exists")
	case r.kind == revisionExact && rawRevision([]byte(*content)) != r.of:
		return conflict("rule changed concurrently")
	}
	return nil
}
