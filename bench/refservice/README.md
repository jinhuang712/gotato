# bench/refservice

The reference service that [GOALS.md](../../docs/runtime/plan/GOALS.md) measures for [B8: Memory per task](../../docs/runtime/plan/GOALS.md#b8-memory-per-task), [B10: Startup time](../../docs/runtime/plan/GOALS.md#b10-startup-time) and [C1: Footprint](../../docs/runtime/plan/GOALS.md#c1-footprint): the smallest program a team would write to embed Gotato in its own Go service. It is a nested Go module, so the root `go test ./...` does not build it; it requires the root module and `adapters/http` (a module of its own), both by `replace`.

Each measure has one command, run from the repository root:

| Measure | Command |
|---|---|
| [B10: Startup time](../../docs/runtime/plan/GOALS.md#b10-startup-time) | `(cd bench/refservice && go test -run '^$' -bench Startup -benchtime 20x .)` |
| [C1: Footprint](../../docs/runtime/plan/GOALS.md#c1-footprint) | `bench/refservice/footprint.sh` |
| [B8: Memory per task](../../docs/runtime/plan/GOALS.md#b8-memory-per-task) | `bench/refservice/memory.sh` |

`cluster_test.go` runs the service as several processes over one file store, behind a balancer of its own, for [O6: One owner across instances](../../docs/runtime/plan/GOALS.md#o6-one-owner-across-instances). On SIGTERM the service lets the Runs in flight finish, sends their answers and then leaves.

The benchmark reports `ms/start`, from process start to the first 200 from `/healthz`. `footprint.sh` prints one JSON object with module counts, binary size, Go version and platform. `memory.sh` starts the stripped binary on a free port and prints one JSON object with its resident memory idle and after 200 `GET /healthz` and 200 `POST /v1/sessions`, in KB and MB.
