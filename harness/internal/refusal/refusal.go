// Package refusal makes the errors of a package that keeps what a person wrote:
// each carries the code a Client is answered with, from where it is made.
package refusal

import (
	"errors"
	"fmt"
	"strings"

	"github.com/jinhuang712/gotato/models"
)

// Of is an error with the code of sentinel that says why in the words of
// format. errors.Is finds sentinel in it.
func Of(sentinel *models.RuntimeError, format string, args ...any) error {
	e := models.ErrorOf(sentinel.Code, fmt.Sprintf(format, args...))
	e.Cause = sentinel
	return e
}

// Text is what err says without its code, for a sentence that a person or a
// model reads.
func Text(err error) string {
	if coded, ok := errors.AsType[*models.RuntimeError](err); ok {
		return strings.Replace(err.Error(), coded.Error(), coded.Message, 1)
	}
	return err.Error()
}
