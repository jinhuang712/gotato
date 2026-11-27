package host

import "context"

// This file holds the package's extension points: its Seams, the interfaces and
// function types a team implements to replace a default, with the values they
// are given (decision 058). gotato/extensionpoints_test.go fails when an
// exported interface or function type is declared in another file and is not
// listed there with a reason.

// Admitter decides whether a Run may start on this Instance. It is the one
// policy of admission the Runner does not own: a service has its own reasons
// (one tenant gets ten Runs, another fifty), and only the Runner knows what
// runs on this Instance, so the Admitter is given both, the Run and the
// Instance's Load. The caller's ctx carries who asks: a tenant or a user the
// service put there.
//
// What guards the Instance itself is not the Admitter's and runs before it: a
// draining Instance refuses (ErrDraining), and the memory bound
// (Bounds.MaxActiveSessions, with the eviction of warm copies) refuses a Run
// that would activate one Session too many (ErrOverloaded). Only a Run that
// passed both is asked.
//
// Admit returns a release func, which the Runner calls exactly once when the
// Run ends, whatever its outcome: a per-tenant count taken in Admit is given
// back there. release may be nil. A Run is refused with the error Admit
// returns: build it with gotato.ErrorOf (limit_exceeded, HTTP 429, is the code
// of a limit), and the Runner marks it not run, since nothing started, so a
// load balancer may send the Run to another Instance. An error that is not a
// gotato.RuntimeError is answered as limit_exceeded.
//
// Admit is called with the lock of the Runner's table of Runs held, so that
// Load and the Run it admits are one step and a limit never lets two Runs
// through for one place. It must return quickly, and it must not call the
// Runner. A Run that follows another with the messages the first left
// (FEATURES: leftovers) is part of the Run already admitted and is not asked
// again.
type Admitter interface {
	Admit(ctx context.Context, admission Admission, load Load) (release func(), err error)
}
