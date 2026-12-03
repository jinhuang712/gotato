# `gotato`, the maintainers' test tool

`gotato` is a small command-line tool for the maintainers of this repository. It drives a `host.Runner` in-process, the same object `gotato serve` exposes over HTTP, so it exercises the real behavior of the packages by hand and in tests. It is not shipped and has no contract: its commands, flags, JSON fields and exit codes change freely. It carries no runtime logic of its own; a behavior it needs lives in a package first.

It is a Go module of its own (it runs `serve`, which needs `adapters/http`), with a `replace` to the root module and to `adapters/http`. Build and run it from its directory, `internal/cmd/gotato`: `go run . doctor --json` runs it, and `go build -o "$(mktemp -d)/gotato" .` builds it outside the tree.

## Conventions

- stdout holds the requested data, stderr the diagnostics.
- `--json` prints one JSON document; `--jsonl` prints one JSON object per line.
- In machine mode a failure also writes `{"error", "exit_code", "code", "not_run", "retryable"}` on stdout.
- Exit codes today: `0` ok, `1` runtime error, `2` usage error, `3` not found, `4` the run did not complete.
- `--store DIR` sets the session store; the default is `$GOTATO_HOME/sessions`, else `~/.gotato/sessions`.
- `GOTATO_MODEL` and `GOTATO_GATEWAY_CONFIG` set the defaults of `--model` and `--gateway-config`.
- `--help` on any command prints its usage.

## Models

| `--model` | Behavior |
|---|---|
| `echo` (default) | answers `echo: <prompt>`; no credentials |
| `demo` | prompt `use-tool` calls `demo.echo` then answers; `use-big-tool` returns a large result; no credentials |
| `gateway` | a provider configured by the gateway YAML file ([gatewayconf/gateway.example.yaml](../gatewayconf/gateway.example.yaml)), read through `internal/cmd/gatewayconf` |

## Commands

Run `gotato <command> --help` for the flags.

| Command | What it does |
|---|---|
| `run [--session ID] "prompt"` | runs a prompt on a new or existing Session; `--events jsonl` streams its Events |
| `session create\|list\|show\|fork\|delete` | manage Sessions |
| `session events\|resume\|message\|notice\|abort <id>` | read the log, continue a Session, send it a message or a notice, stop its Run |
| `context inspect\|build\|compact <id>` | see what the model would receive, part by part, and compact the Session |
| `tools list\|describe\|active\|activate\|deactivate` | list and switch the tools of a Session |
| `events --session <id> [--kind K]` | the Session's Events, one per line |
| `serve [--addr HOST:PORT]` | serves the Runner over HTTP (`adapters/http`) |
| `doctor` | checks the store, the models, the gateway configuration and the tools |

## A smoke run

`scripts/cli-scenario.sh`, run from the repository root, builds the tool into `bin/`, creates a Session, runs `use-tool` with the demo model, reads the Events, and inspects and compacts the Context. Every step must exit 0, and every JSON step must print valid JSON; it needs `jq`.
