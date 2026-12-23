// Package refusal makes the errors of a package that keeps what a person wrote:
// each carries the code a Client is answered with, from where it is made.
package refusal

import (
	"errors"
	"fmt"
	"strings"

	"github.com/jinhuang712/gotato/models"
)

// Of is an error with the code of sentinel that says text. errors.Is finds
// sentinel in it.
func Of(sentinel *models.RuntimeError, text string) error {
	e := models.ErrorOf(sentinel.Code, text)
	e.Cause = sentinel
	return e
}

// Because is an error with the code of sentinel that says why in the words of
// format, after those of sentinel.
func Because(sentinel *models.RuntimeError, format string, args ...any) error {
	return Of(sentinel, sentinel.Message+": "+fmt.Sprintf(format, args...))
}

// Detail is what an error that Because made of sentinel says after the words of
// sentinel, and false for any other error.
func Detail(err error, sentinel *models.RuntimeError) (string, bool) {
	coded, ok := errors.AsType[*models.RuntimeError](err)
	if !ok || !errors.Is(err, sentinel) {
		return "", false
	}
	return strings.CutPrefix(coded.Message, sentinel.Message+": ")
}

// Text is what err says without its code, for a sentence that a person or a
// model reads.
func Text(err error) string {
	if coded, ok := errors.AsType[*models.RuntimeError](err); ok {
		return strings.Replace(err.Error(), coded.Error(), coded.Message, 1)
	}
	return err.Error()
}
