package client

import (
	"errors"
	"io/fs"
	"net"
	"syscall"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

// Loss is what a Client lost when it lost a Session's stream or its Daemon. It
// says what is worth trying next.
type Loss int

const (
	// LossNone is no loss.
	LossNone Loss = iota
	// LossConnection is a connection that broke, or an answer that failed: the
	// same may work when it is tried again.
	LossConnection
	// LossDaemon is a Daemon that ends or has ended. Another one is to be found
	// or started, which a Client that Connect returned does by itself for its
	// next connection. An error that is ErrStart too says that none can be had.
	LossDaemon
	// LossSession is a Session that is gone, and nothing brings it back.
	LossSession
)

// LossOf sorts the error that ended a Session's stream or the Notices, or that
// kept a Client from its Daemon. Whoever decides what to do after a loss asks
// it.
func LossOf(err error) Loss {
	switch {
	case err == nil:
		return LossNone
	case IsCode(err, string(models.CodeNotFound)):
		return LossSession
	case errors.Is(err, ErrStart), errors.Is(err, errEnding), IsCode(err, contract.RuntimeCodeDraining), nobodyListens(err):
		return LossDaemon
	}
	return LossConnection
}

// nobodyListens reports whether a dial failed because no Daemon listens on the
// socket: it refuses, or its file is missing. A slow answer is no such failure.
func nobodyListens(err error) bool {
	dial, ok := errors.AsType[*net.OpError](err)
	return ok && dial.Op == "dial" && (errors.Is(dial, syscall.ECONNREFUSED) || errors.Is(dial, fs.ErrNotExist))
}
