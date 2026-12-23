// Package models declares the vocabulary of a model call and of one agent: a
// Message and its parts, the Model a program calls for a reply and the request
// and events of that call, a Tool and what builds one from a Go function, and
// the error that every Gotato layer returns. It holds values in memory and does
// no reads and no writes: it imports the standard library only, and none of the
// packages that reach a file, a network or a database.
//
// A program that only calls a model imports models and models/wire. The
// live Session that runs an agent, with its queue, its Events and its
// subscriptions, is package core, which builds on these declarations and
// names each of them as its own.
//
// # Where things are
//
//   - types.go: Message, ContentPart, Role, ToolCall, ToolResult, Usage,
//     StopReason, NoticeInfo, SpilledResult and the IDs.
//   - model.go: ModelRequest, ModelEvent, ModelConfig, ModelFacts, Sampling
//     and the cache anchors; window.go: Window; retry.go: ModelRetry.
//   - tool.go: ToolSpec, ToolEffect, ToolUse; toolfunc.go: a Tool from a Go
//     function; toolschema.go: the InputSchema of its input type;
//     callthrough.go: PickToolName, CallToolName and CallEnvelope, the call of
//     a Tool that the request does not declare.
//   - errors.go: RuntimeError and its codes, held there by
//     TestErrorsAreDeclaredInOneFile.
//   - extensions.go: Model, ModelStream, Tool and ToolSet, held there by
//     TestExtensionsAreDeclaredInOneFile.
//   - clone.go: the deep copies the values make of their parts.
//   - reply.go: ReplyBuilder, which builds a reply's Message from the
//     ModelEvents of its stream.
package models
