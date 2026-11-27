package profile

import (
	"errors"

	"github.com/jinhuang712/gotato/gotato"
)

// DecodeAgentProfile is decodeAgentProfile, for the tests of the package.
var DecodeAgentProfile = decodeAgentProfile

// Model is model, for the tests of the package.
func (c *Catalog) Model(name string) (gotato.Model, error) { return c.model(name) }

// UnknownKind is the kind of the unknown name err reports: "model", "tool" or
// "toolset", and "" when err is no such error.
func UnknownKind(err error) string {
	var unknown *unknownNameError
	if errors.As(err, &unknown) {
		return unknown.Kind
	}
	return ""
}

// WidenBound is the bound the TaskSpec widens as err reports, and "" when err
// is no such error.
func WidenBound(err error) string {
	var widen *widenError
	if errors.As(err, &widen) {
		return widen.Bound
	}
	return ""
}
