// Package rules defines Gotato-specific atomic behavioral rules: their data
// model, strict Markdown frontmatter parsing and formatting, glob path
// matching, deterministic ordering and prompt rendering, and cross-process
// safe file storage.
package rules

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/jinhuang712/gotato/harness/contract"
)

// Sentinel errors returned by rule validation and storage operations.
var (
	// ErrNotFound reports that no rule file exists for the requested scope and slug.
	ErrNotFound = errors.New("rules: not found")
	// ErrInvalid reports malformed rule input, frontmatter, slug, or path.
	ErrInvalid = errors.New("rules: invalid")
	// ErrConflict reports that a rule file changed concurrently or already exists.
	ErrConflict = errors.New("rules: conflict")
)

// Layer names the configuration layer a rule comes from.
type Layer string

const (
	// LayerGlobal applies across every Session from the user's global rules directory.
	LayerGlobal Layer = "global"
	// LayerWorkspace applies to a Session's bound plain folder or named Workspace.
	LayerWorkspace Layer = "workspace"
	// LayerFolder applies to a folder bound by a named Workspace.
	LayerFolder Layer = "folder"
)

// Priority ranks rules within the same required group and layer.
type Priority string

const (
	// PriorityHigh is the highest priority tier.
	PriorityHigh Priority = "high"
	// PriorityNormal is the default priority tier.
	PriorityNormal Priority = "normal"
	// PriorityLow is the lowest priority tier.
	PriorityLow Priority = "low"
)

// maxSlugLen bounds a rule filename stem so paths stay portable across OSes.
const maxSlugLen = 80

// versionBytes is how much of a text's SHA-256 its version keeps.
const versionBytes = 6

// Rule is one Gotato-specific atomic rule file parsed from Markdown.
type Rule struct {
	// Key uniquely identifies the rule across layers and bound folders:
	// "<layer>:<source>:<slug>".
	Key string
	// Slug is the single-component filename stem without ".md".
	Slug string
	// Layer is global, workspace, or folder.
	Layer Layer
	// Source is the owning root directory or opaque external source identifier.
	Source string
	// Path is the absolute file path or logical path from a custom Source.
	Path string
	// Description is an optional one-line summary for inspection and listings.
	Description string
	// Required distinguishes hard constraints (true, default) from soft
	// preferences (false).
	Required bool
	// Priority is high, normal (default), or low.
	Priority Priority
	// Enabled controls whether the rule takes effect (true by default).
	Enabled bool
	// Paths holds optional glob patterns; empty means always-on, non-empty
	// means activated on demand when file tools touch a matching path.
	Paths []string
	// Body is the trimmed Markdown instruction body after frontmatter.
	Body string
	// Bytes is the size of the raw rule content in bytes.
	Bytes int64
	// Hash is the short semantic version digest that changes whenever the
	// effective rule fields or body change.
	Hash string
	// Revision is the full SHA-256 hex digest of the raw bytes on disk, used
	// for optimistic concurrency checks on writes and proposal approvals.
	Revision string
}

// ValidateLayer reports whether l is a supported rule layer.
func ValidateLayer(l Layer) bool {
	return l == LayerGlobal || l == LayerWorkspace || l == LayerFolder
}

// ValidatePriority reports whether p is a supported priority tier.
func ValidatePriority(p Priority) bool {
	return p == PriorityHigh || p == PriorityNormal || p == PriorityLow
}

// ValidSlug validates that slug is a safe single-component rule filename stem.
func ValidSlug(slug string) error {
	// [SECURITY] rule slugs map directly to "<slug>.md" filenames and must never traverse directories or smuggle hidden files.
	if slug == "" || len(slug) > maxSlugLen {
		return fmt.Errorf("%w: slug must be 1..%d characters", ErrInvalid, maxSlugLen)
	}
	if hasForbiddenSlugForm(slug) {
		return fmt.Errorf("%w: invalid slug %q", ErrInvalid, slug)
	}
	for i, r := range slug {
		if !isSlugRune(i, r) {
			return fmt.Errorf("%w: slug %q must use letters, digits, '-', '_' or '.'", ErrInvalid, slug)
		}
	}
	return nil
}

func hasForbiddenSlugForm(slug string) bool {
	return strings.HasPrefix(slug, ".") ||
		strings.HasSuffix(slug, ".") ||
		strings.ContainsAny(slug, "/\\\x00") ||
		strings.HasSuffix(strings.ToLower(slug), ".md")
}

func isSlugRune(pos int, r rune) bool {
	if unicode.IsControl(r) || unicode.IsSpace(r) {
		return false
	}
	if isASCIIAlphaNum(r) {
		return true
	}
	return pos > 0 && (r == '-' || r == '_' || r == '.')
}

func isASCIIAlphaNum(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}

// RuleKey builds the stable cross-layer identity for a rule.
func RuleKey(layer Layer, source, slug string) string {
	return contract.RuleKey(string(layer), source, slug)
}

// IsPathScoped reports whether the rule activates only when matching paths are accessed.
func (r Rule) IsPathScoped() bool { return len(r.Paths) > 0 }

// Active reports whether the rule is enabled and carries non-empty instructions.
func (r Rule) Active() bool { return r.Enabled && strings.TrimSpace(r.Body) != "" }

// Summary returns Description when set, or derives a one-line summary from Body.
func (r Rule) Summary() string {
	if s := strings.TrimSpace(r.Description); s != "" {
		return s
	}
	for line := range strings.SplitSeq(r.Body, "\n") {
		trimmed := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "#"))
		if trimmed != "" {
			return trimmed
		}
	}
	return r.Slug
}

// ContentHash computes the short semantic version digest of r's effective fields.
func (r Rule) ContentHash() string {
	payload := struct {
		Layer       Layer    `json:"layer"`
		Slug        string   `json:"slug"`
		Description string   `json:"description"`
		Required    bool     `json:"required"`
		Priority    Priority `json:"priority"`
		Enabled     bool     `json:"enabled"`
		Paths       []string `json:"paths,omitempty"`
		Body        string   `json:"body"`
	}{
		Layer:       r.Layer,
		Slug:        r.Slug,
		Description: r.Description,
		Required:    r.Required,
		Priority:    r.Priority,
		Enabled:     r.Enabled,
		Paths:       r.Paths,
		Body:        r.Body,
	}
	encoded, _ := json.Marshal(payload)
	return VersionOf(string(encoded))
}

// VersionOf is a short version of text, which changes when text does.
func VersionOf(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:versionBytes])
}

// RawRevision returns the full SHA-256 hex digest of raw file bytes.
func RawRevision(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Clone returns a deep copy of r.
func (r Rule) Clone() Rule {
	r.Paths = slices.Clone(r.Paths)
	return r
}
