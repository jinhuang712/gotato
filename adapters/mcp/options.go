package mcp

import (
	"time"

	"github.com/jinhuang712/gotato/models"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// ToolSetOption configures a ToolSet.
type ToolSetOption func(*config)

type config struct {
	description string
	effects     map[string]models.ToolEffect
	// defaultEffect is the Effect of a tool with no annotations, when
	// hasDefaultEffect.
	defaultEffect    models.ToolEffect
	hasDefaultEffect bool
	filter           func(*sdk.Tool) bool
	rename           func(string) string
	sequentialWrites bool
	cacheTTL         time.Duration
	// connectTimeout bounds one connect (the transport and the initialize
	// exchange); not above zero means no bound.
	connectTimeout time.Duration
}

// DefaultConnectTimeout is the bound of one connect when WithConnectTimeout
// is not given.
const DefaultConnectTimeout = 10 * time.Second

// WithConnectTimeout bounds one connect to the server: the transport and the
// initialize exchange. A server that accepts the connection and never answers
// ends the connect with an error after d, and the ToolSet is unavailable for
// that Run. The default is DefaultConnectTimeout; zero or less means no bound
// (the caller's context still ends it).
func WithConnectTimeout(d time.Duration) ToolSetOption {
	return func(c *config) { c.connectTimeout = d }
}

// WithDescription sets the ToolSet's description, which the catalog shows.
func WithDescription(text string) ToolSetOption {
	return func(c *config) { c.description = text }
}

// WithToolEffect sets the Effect of one tool (by its name on the server),
// replacing the one its annotations give.
func WithToolEffect(tool string, effect models.ToolEffect) ToolSetOption {
	return func(c *config) { c.effects[tool] = effect }
}

// WithDefaultEffect sets the Effect of a tool whose server sent no annotations
// at all (a tool with annotations that declare nothing is not that tool: the
// MCP defaults give it destructive). The order is WithToolEffect, then the
// annotations, then WithDefaultEffect, then destructive. A server that sends
// no annotations hides every tool under WithMaxEffect unless this sets one;
// set it only for a server whose tools you know.
func WithDefaultEffect(effect models.ToolEffect) ToolSetOption {
	return func(c *config) { c.defaultEffect, c.hasDefaultEffect = effect, true }
}

// WithToolFilter keeps out the tools for which keep returns false; Skipped
// reports each with the reason "filtered". keep sees the tool as the server
// sent it, under the server's own name, before any rename. A panic in keep
// leaves that tool out (Skipped says so) and does not reach the caller.
func WithToolFilter(keep func(*sdk.Tool) bool) ToolSetOption {
	return func(c *config) { c.filter = keep }
}

// WithToolRename changes the name the Model sees: rename gets the server's
// name and returns the new one. Only that name changes: WithToolEffect and
// WithToolFilter, and the call to the server, keep the server's own name. A
// new name that another tool already has, or an empty one, leaves the tool out
// and Skipped reports it; so does a panic in rename.
func WithToolRename(rename func(string) string) ToolSetOption {
	return func(c *config) { c.rename = rename }
}

// WithSequentialWrites marks every tool whose Effect is above read as
// Sequential, so it never runs beside another Tool of its Turn when the
// Session allows parallel Tools (MaxParallelTools above 1). Tools of the
// adapter are not Sequential by default, and the core groups Tools without
// looking at their Effect.
func WithSequentialWrites() ToolSetOption {
	return func(c *config) { c.sequentialWrites = true }
}

// WithListCache keeps a tool list for ttl, so a Run that resolves the ToolSet
// does not ask the server for it again unless the server sent list_changed or
// the ToolSet connected again since the list was read.
// The default 0 asks the server at every resolution (one request per Run),
// which sees a change even when the server cannot notify.
func WithListCache(ttl time.Duration) ToolSetOption {
	return func(c *config) { c.cacheTTL = ttl }
}
