<div align="center">

<img src="assets/gotato-logo.webp" alt="Gotato" width="560">

<img src="assets/tagline.svg" alt="A minimal Go library that turns cloud services into cloud agents: distributed, efficient and stable from day 1." width="860">

🎯 **Our mission: Agent-as-a-Service.** Ultimately, any service can easily become an agent. The agent becomes the cloud service itself.

[![CI](https://github.com/jinhuang712/gotato/actions/workflows/ci.yml/badge.svg)](https://github.com/jinhuang712/gotato/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/jinhuang712/gotato.svg)](https://pkg.go.dev/github.com/jinhuang712/gotato)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)
![Go](https://img.shields.io/badge/Go-1.24%2B-00ADD8?logo=go&logoColor=white)
![Status](https://img.shields.io/badge/status-pre--release-orange)
![Core](https://img.shields.io/badge/core-standard%20library%20only-brightgreen)

</div>

Gotato is a Go monorepo for two aligned product lines:

- **Gotato Runtime** ([docs/runtime/README.md](docs/runtime/README.md)) — a minimal, synchronous Go library (`gotato`, `record`, `store`, `profile`, `model`, `host`, `testkit`) and optional adapters (`adapter/http`, `adapter/mcp`) for running purpose-built agents inside multi-instance Go cloud services. Conversations live in your store rather than in process memory, with a standard-library-only core.
- **Gotato Desktop** ([apps/desktop/README.md](apps/desktop/README.md)) — a native Go desktop application (`gotato-desktop`), agent harness, and headless CLI (`gotato-run`) built strictly on top of the Runtime's public API with no cgo and no webview.

## Monorepo modules

The repository holds seven independent Go modules checked by `scripts/check.sh` and CI:

| Module | Go version | What it is | Entry doc |
|---|---|---|---|
| `.` | 1.24 | Core runtime library (`gotato`, `ref`, `record`, `store`, `profile`, `model`, `host`, `testkit`) | [docs/runtime/README.md](docs/runtime/README.md) |
| `adapter/http` | 1.24 | HTTP & SSE API over `host.Runner` | [docs/runtime/specs/http.md](docs/runtime/specs/http.md) |
| `adapter/mcp` | 1.25 | MCP server tools as a `gotato.ToolSet` | [docs/runtime/specs/mcp.md](docs/runtime/specs/mcp.md) |
| `apps/desktop` | 1.27.3 | Native desktop app (`gotato-desktop`), harness, and `gotato-run` | [apps/desktop/README.md](apps/desktop/README.md) |
| `examples/larkbot` | 1.26 | Multi-instance Lark chat bot example with local `kind` cluster | [examples/larkbot/README.md](examples/larkbot/README.md) |
| `bench/refservice` | 1.24 | Reference service measured by Runtime `GOALS.md` | [bench/refservice/README.md](bench/refservice/README.md) |
| `internal/cmd/gotato` | 1.24 | Maintainers' internal test CLI (unversioned) | [internal/cmd/gotato/README.md](internal/cmd/gotato/README.md) |

## Quick start

### Gotato Runtime (Go library)

```sh
go get github.com/jinhuang712/gotato@v0.3.0
go get github.com/jinhuang712/gotato/adapter/http@v0.3.0 # optional
go get github.com/jinhuang712/gotato/adapter/mcp@v0.3.0  # optional, requires Go 1.25+
```

See [docs/runtime/README.md](docs/runtime/README.md) for minimal usage, layer architecture, and the full Runtime documentation map.

### Gotato Desktop

From `apps/desktop` (with `ANTHROPIC_API_KEY` set or stored in `~/.config/gotato/env`):

```sh
cd apps/desktop
go run ./cmd/gotato-desktop           # native window
go run ./cmd/gotato-run "your prompt" # headless prompt, JSON lines out
```

See [apps/desktop/README.md](apps/desktop/README.md) for environment options and current status.

## Docs

| Doc | Answers |
|---|---|
| [ROADMAP.md](ROADMAP.md) | Monorepo dashboard: current state, next focus, and links into every module |
| [AGENTS.md](AGENTS.md) | Repository-wide engineering rules, doc conventions, and checks |
| [CONTRIBUTING.md](CONTRIBUTING.md) | Contributing workflow, module Go versions, checks, and release procedure |
| [docs/runtime/README.md](docs/runtime/README.md) | Gotato Runtime: install, architecture, specs, features, issues, goals, decisions |
| [apps/desktop/README.md](apps/desktop/README.md) | Gotato Desktop: overview, design, features, roadmap, issues, goals |
| [examples/larkbot/README.md](examples/larkbot/README.md) | Multi-instance Lark chat bot example and cluster scenarios |
| [bench/refservice/README.md](bench/refservice/README.md) | Reference service benchmarks for startup, RSS, and footprint |
| [internal/cmd/gotato/README.md](internal/cmd/gotato/README.md) | Maintainers' internal test CLI |
| [skills/gotato/SKILL.md](skills/gotato/SKILL.md) | Coding-agent skill for embedding Gotato Runtime in a Go project |

## License

Gotato is licensed under the [Apache License 2.0](LICENSE).
