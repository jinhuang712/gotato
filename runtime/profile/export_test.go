package profile

import (
	"errors"

	"github.com/jinhuang712/gotato/models"
)

// DecodeAgentProfile is decodeAgentProfile, for the tests of the package.
var DecodeAgentProfile = decodeAgentProfile

// Model is modelNamed, for the tests of the package.
func (c *Catalog) Model(name string) (models.Model, error) { return c.modelNamed(name) }

// UnknownKind is the kind of the unknown name err reports: "model", "tool" or
// "toolset", and "" when err is no such error.
func UnknownKind(err error) string {
	if unknown, ok := errors.AsType[*unknownNameError](err); ok {
		return unknown.Kind
	}
	return ""
}

// WidenBound is the bound the TaskSpec widens as err reports, and "" when err
// is no such error.
func WidenBound(err error) string {
	if widen, ok := errors.AsType[*widenError](err); ok {
		return widen.Bound
	}
	return ""
}
