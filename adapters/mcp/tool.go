package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/jinhuang712/gotato/core"
	"github.com/jinhuang712/gotato/models"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// tool is one MCP tool as a models.Tool.
type tool struct {
	set *ToolSet
	// name is the server's own name for the tool, which is what a call names
	// and what the tool is known by. The Model sees the name in spec.
	name string
	spec models.ToolSpec
}

var _ models.Tool = (*tool)(nil)

// newTool makes the tool for t. name is what the Model sees; the Effect, the
// schema title and the call to the server keep the server's own t.Name.
func newTool(set *ToolSet, t *sdk.Tool, name string) *tool {
	effect, ok := set.cfg.effects[t.Name]
	switch {
	case ok:
	case t.Annotations == nil:
		effect = set.cfg.defaultEffect
	default:
		effect = effectOf(t.Annotations)
	}
	return &tool{set: set, name: t.Name, spec: models.ToolSpec{
		ID:           name,
		Name:         name,
		Sequential:   set.cfg.sequentialWrites && effect != models.ToolEffectRead,
		Description:  t.Description,
		InputSchema:  slimSchema(t.Name, t.InputSchema),
		OutputSchema: slimSchema(t.Name, t.OutputSchema),
		Effect:       effect,
	}}
}

// effectOf maps a tool's annotations to its Effect, with the defaults of the
// MCP specification for a hint the server left out: not read-only, destructive
// and open world.
//
//	readOnlyHint                       read
//	not destructive, closed world      write_local
//	not destructive, open world        write_external
//	anything else                      destructive
func effectOf(a *sdk.ToolAnnotations) models.ToolEffect {
	if a.ReadOnlyHint {
		return models.ToolEffectRead
	}
	if a.DestructiveHint == nil || *a.DestructiveHint {
		return models.ToolEffectDestructive
	}
	if a.OpenWorldHint == nil || *a.OpenWorldHint {
		return models.ToolEffectWriteExternal
	}
	return models.ToolEffectWriteLocal
}

func (t *tool) Spec() models.ToolSpec { return t.spec }

// Execute calls the tool on the server. The Run's ctx cancels the call. A
// protocol or transport failure is an error; a result the server marks
// isError is a failed Tool Result the model reads.
func (t *tool) Execute(ctx context.Context, use models.ToolUse, progress models.ToolProgressFunc) (models.ToolResult, error) {
	params := &sdk.CallToolParams{Name: t.name}
	if len(bytes.TrimSpace(use.Arguments)) > 0 {
		params.Arguments = json.RawMessage(use.Arguments)
	}
	if progress != nil {
		defer t.trackProgress(params, progress)()
	}
	var result *sdk.CallToolResult
	err := t.set.conn.on(ctx, notSent, func(l *link) (err error) {
		// The check and the call are over the same link, so no other
		// connection's list can answer for this one.
		if err := t.checkUnchanged(ctx, l); err != nil {
			return err
		}
		if result, err = l.session.CallTool(ctx, params); err != nil {
			return t.callFailure(err)
		}
		return nil
	})
	if _, named := errors.AsType[callError](err); err != nil && !named {
		err = t.named(err)
	}
	if err != nil {
		return models.ToolResult{}, err
	}
	return convertResult(result), nil
}

// checkUnchanged refuses a call when the server has another tool under this
// name than the one the Model was given, as of the last list that was read. It
// asks the server only when that list is stale: the server said that it
// changed, or the connection was made anew.
func (t *tool) checkUnchanged(ctx context.Context, l *link) error {
	listed := l.current()
	if listed == nil {
		var err error
		if listed, err = t.set.read(ctx, l); err != nil {
			return callError{cause: t.named(err), public: t.notTaken(), unsent: true}
		}
	}
	// [SECURITY] a tool that was listed as reading, and allowed as such, never runs as one that writes.
	if now := listed.find(t.name); now != nil && now.spec.ID == t.spec.ID && now.spec.Effect == t.spec.Effect &&
		bytes.Equal(now.spec.InputSchema, t.spec.InputSchema) {
		return nil
	}
	why := fmt.Sprintf("mcp %s.%s: the server changed this tool since it was listed, so the call was not made", t.set.name, t.name)
	return callError{cause: errors.New(why), public: why}
}

// trackProgress registers progress for params under a new token and returns
// the function that removes it.
func (t *tool) trackProgress(params *sdk.CallToolParams, progress models.ToolProgressFunc) func() {
	// A server sends progress only to a call that carries a token.
	token := fmt.Sprintf("gotato-%d", t.set.tokens.Add(1))
	params.SetProgressToken(token)
	t.set.progress.Store(token, progress)
	return func() { t.set.progress.Delete(token) }
}

// callError is a failed call to the server. The model reads its public text,
// which says whether the call may have run, since that decides whether it may
// send the call again.
type callError struct {
	cause error
	// [SECURITY] the SDK's error names URLs and hosts, so it stays the cause; the public text is fixed, or the server's own words.
	public string
	// unsent says that the server did not run the call and that it may be sent
	// again.
	unsent bool
}

var _ core.PublicError = callError{}

func (e callError) Error() string  { return e.cause.Error() }
func (e callError) Unwrap() error  { return e.cause }
func (e callError) Public() string { return e.public }

// notSent reports whether err says that the call never ran because the link was
// gone, so that it may be sent over a new one.
func notSent(err error) bool {
	failed, ok := errors.AsType[callError](err)
	return ok && failed.unsent && gone(err)
}

// callFailure is the error of a call that was sent and brought no result.
func (t *tool) callFailure(err error) callError {
	// A server that forgot the session (it restarted) answers 404 before it
	// runs anything.
	if errors.Is(err, sdk.ErrSessionMissing) {
		return callError{cause: t.named(err), public: t.notTaken(), unsent: true}
	}
	says := "the call failed, and it may have run"
	if words, refused := answered(err); refused {
		says = "the server answered with an error: " + words
	} else if words != "" {
		says = "the server answered with an error, and the call may have run: " + words
	}
	return callError{cause: t.named(err), public: fmt.Sprintf("mcp %s.%s: %s", t.set.name, t.name, says)}
}

// codeRejected is the code by which the SDK marks a failure of its own
// transport, in the type of a server's error.
const codeRejected = -32005

// refusals are the codes by which a server says that it ran nothing: it could
// not read the call, does not know the tool, or takes no such arguments. Any
// other code may be of a tool that failed half way.
var refusals = []int64{jsonrpc.CodeParseError, jsonrpc.CodeInvalidRequest, jsonrpc.CodeMethodNotFound, jsonrpc.CodeInvalidParams}

// answered is what a server said in place of a result, such as which argument is
// wrong, and whether it refused the call by it. It is empty when no answer came.
// The model reads it like the content of a failed result.
func answered(err error) (words string, refused bool) {
	answer, ok := errors.AsType[*jsonrpc.Error](err)
	if !ok || gone(err) || answer.Code == codeRejected {
		return "", false
	}
	return shortText(answer.Message), slices.Contains(refusals, answer.Code)
}

func (t *tool) named(err error) error {
	return fmt.Errorf("mcp %s.%s: %w", t.set.name, t.name, err)
}

// notTaken is what the model reads of a call that the server did not run.
func (t *tool) notTaken() string {
	return fmt.Sprintf("mcp %s.%s: the server did not take the call", t.set.name, t.name)
}
