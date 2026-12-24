package sandbox

import (
	"errors"

	"github.com/jinhuang712/gotato/harness/contract"
	"github.com/jinhuang712/gotato/models"
)

var (
	// errUnknownTask is returned for the ID of a task the Sandbox never started.
	errUnknownTask = models.ErrorOf(models.CodeNotFound, "sandbox: unknown task")
	// errClosed is returned for a task that comes once the Sandbox is closed.
	errClosed = errors.New("the sandbox is closed")
	// errOutputGone is returned for a task whose log was removed.
	errOutputGone = models.ErrorOf(contract.CodeOutputGone, "sandbox: the output of the task is gone")
	// errNoOutput is returned for a task of an Executor that is no
	// TaskOutputReader.
	errNoOutput = &models.RuntimeError{Code: contract.CodeOutputUnavailable, NotRun: true, Message: "sandbox: this execution backend does not give the output of a task"}
)
