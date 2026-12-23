package rules

import (
	"slices"

	"github.com/jinhuang712/gotato/harness/contract"
)

// Info is r as a Client reads it.
func (r Rule) Info() contract.AtomicRuleInfo {
	return contract.AtomicRuleInfo{
		Key:         r.Key,
		Slug:        r.Slug,
		Layer:       string(r.Layer),
		Source:      r.Source,
		Path:        r.Path,
		Description: r.Description,
		Required:    r.Required,
		Priority:    string(r.Priority),
		Enabled:     r.Enabled,
		Paths:       slices.Clone(r.Paths),
		Body:        r.Body,
		Bytes:       r.Bytes,
		Hash:        r.Hash,
		Revision:    r.Revision,
	}
}
