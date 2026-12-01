# MCP adapter

A team that already runs tools as MCP servers should not wrap each one in Go. The MCP adapter turns one server into one tool set of the core, so its tools reach a Session through the same catalog, Effect cap and checks as any other tool. It builds tools only, on the official MCP Go SDK, and it is a Go module of its own, so a service without MCP carries none of it. It is the `adapters/mcp/` part of the [map](ARCHITECTURE.md).

## One server, one tool set, one connection

A server is named once, and its tools are `<name>.<tool>` to the model. Every Session of the instance that installs the same tool set shares one connection to the server.

```text
 Sessions of one instance              the tool set                         MCP server
   a Run starts: resolve ───────────▶ connect once, within a bound ──────▶ initialize
                                      list the tools ─────────────────────▶ tools/list
   ◀── tools, with Effect and schema                                          │
   a call, with the Run's context ──▶ tools/call + progress token ─────────▶ │
   ◀── Tool Result; progress as Events ◀──────────────────────────────────────┘
          the session is forgotten (404) ─▶ connect again, send the call once more
```

Creating the tool set connects to nothing, so a server that is down never fails the setup. A connection that closes, or a session the server forgot, is dropped and made again, and a call the server answered with 404 is sent once more, since the server never ran it. The code that made the tool set closes it; a Session never does.

Two transports are offered. Streamable HTTP is used without state, so any instance can make any call. A subprocess speaks MCP over its standard input and output. A stateful server behind a round-robin balancer should be stateless or sit behind session affinity.

## The tool list

At every resolution, once per Run, the adapter asks the server for its tools, unless a list cache is set. Each tool on the list passes four steps before the core sees it:

```text
 server's tool ─▶ filter ─▶ rename ─▶ Effect ─▶ slim schema ─▶ a tool of the core
                  keep it?   the name   from the      drop what costs tokens
                             the model  annotations   and says nothing
                             sees
```

A rename changes only the name the model sees: the Effect, the filter and the call to the server keep the server's own name. The schema's keys are sorted, so the bytes are the same on every instance. A tool the server describes wrongly is reported with the reason, and one bad entry never takes the good tools of the server with it. The tool set's description in the catalog stays the same across reconnects, because it is part of the prompt and a changing one would be a new prefix.

## Effect from the annotations

A tool's Effect is chosen in a fixed order:

1. the Effect the team set for that tool, by its name on the server;
2. the Effect its annotations give;
3. the Effect the team set for a server that sends no annotations at all;
4. `destructive`.

The annotations map with the MCP specification's defaults for a hint left out: read-only is `read`; not destructive in a closed world is `write_local`; not destructive in an open world is `write_external`; anything else is `destructive`. A tool with annotations that declare nothing is destructive, and a tool's name is never read as its Effect. The adapter's tools are not sequential, so a team that wants a server's writes alone marks every tool above `read` as sequential with one option.

## A call

A call passes the Run's context to the SDK, so stopping the Run cancels the call, and the server's progress notifications become the tool's progress Events. The table shows how a result is mapped to what the model can read.

| The server sends | The model reads |
|---|---|
| text | a text part |
| an image | an image part |
| structured content | a JSON part; a text block that only repeats it is dropped |
| an embedded text resource | its text under a header with its URI |
| an embedded image | an image part |
| audio, a resource link, another resource | one line that names the content and its size |
| a result marked as an error | a failed Tool Result whose content the model reads |

`_meta` is copied without the key that marks Gotato's own text, so a server cannot write tagged text as the system. A transport or protocol failure never reaches the model in the SDK's words, which name URLs and hosts. A tool that asks for input in the middle of a call gets no answer, because there is no person to ask, and the call ends with a failed result that says so.

## Authentication

Authentication is the HTTP client the team passes: a fixed header, a refreshing token or mutual TLS. A round tripper sees each request's context, so it can send the end user's token on each call though the connection is shared. The client's overall timeout must stay unset, because it cuts the long-lived event stream the transport keeps open. The MCP authorization flow is not offered.

## See also
[ARCHITECTURE.md](ARCHITECTURE.md), the guidelines [stay inside the boundary](../DESIGNS.md#6-stay-inside-the-boundary) and [what an Agent may do is read from its definition](../DESIGNS.md#7-what-an-agent-may-do-is-read-from-its-definition), [F13: MCP adapter](../FEATURES.md#f13-mcp-adapter), and decisions [011: Bounds and tool output](../plan/decisions/011-an-agents-bounds-are-its-tools-and-its-effect-cap.md), [025: Callers, credentials, quotas](../plan/decisions/025-callers-credentials-and-quotas-belong-to-the-service.md), [026: No machine, client or catalog](../plan/decisions/026-gotato-ships-no-machine-no-client-and-no-tool-catalog.md) and [039: Tools load from a catalog](../plan/decisions/039-tools-load-one-by-one-from-a-catalog.md).
