# Install

> [Wiki](../README.md) › [How-to](../README.md#how-to) › Install

By the end of this page you have Gotato in your `go.mod`. Pin a release: `v0.3.0` is the latest. Gotato needs Go 1.24 (1.25 with `adapter/mcp`).

## The runtime

The root module holds the core, the Record, the store, the Runner, and the model bridge. It needs Go 1.24.

```sh
go get github.com/jinhuang712/gotato@v0.3.0
```

Import the core under the name `gotato`, which is the name of its package:

```go
import "github.com/jinhuang712/gotato/gotato"
```

Do not use `@main` in a service: it moves each time you run it. From 0.2.0 on, a break has an entry in [CHANGELOG.md](../../CHANGELOG.md), with the before and after; read it when you move to a new version.

## The MCP adapter

`adapter/mcp` is a module of its own, tagged `adapter/mcp/v0.3.0`. It requires the runtime at the same version, so one command adds it:

```sh
go get github.com/jinhuang712/gotato/adapter/mcp@v0.3.0
```

The adapter needs Go 1.25 (the MCP SDK it uses requires it), and `go get` raises the `go` line of your module to match.

## The HTTP adapter

`adapter/http` is a module of its own as well, like `adapter/mcp`, tagged `adapter/http/v0.3.0`, its first release; the root module carries no HTTP API. It requires the runtime at the same version, so one command adds it:

```sh
go get github.com/jinhuang712/gotato/adapter/http@v0.3.0
```

Its package is named `http`, like `net/http`, so a program that imports both gives this one an alias: `httpapi "github.com/jinhuang712/gotato/adapter/http"`.

## Check it

`go mod tidy` drops a `require` that no file imports yet, and `go doc` then finds nothing. Write the import first, then run `go mod tidy`.

```go
ctx := context.Background()
s, err := gotato.NewSession(ctx, gotato.WithModel(myModel))
```

If this builds, you are ready for [Getting started](../tutorials/getting-started.md). The Go code of this page compiles, which `scripts/check.sh` checks, and no test runs it.
