# 005. Client–Daemon separation with single-binary self-spawn

Decided: 2026-11-29; the upgrade and Set Aside as they stand here on 2026-12-08

---

## The problem

Keeping agent execution in the same process as the desktop window ties every running Session to window lifetime: a window crash, an accidental quit, or an application upgrade cuts active Runs short and separates local execution from remote access. Conversely, requiring a separate daemon installer or binding one fixed Unix socket complicates local distribution and forces active Runs to be killed during an upgrade.

---

## The choice

The native desktop window (`window/`) runs as a pure Client, and agent execution lives in a separate local Daemon process (`cmd/gotato-desktop daemon`) built from the same single-module codebase as decision 004:

- **One zero-cgo binary with self-spawn:** `go build ./cmd/gotato-desktop` produces one binary. Running it with no arguments starts the UI Client; `cmd/gotato-desktop daemon` runs the Daemon. When no reachable Daemon exists, the Client inspects `os.Executable()` and spawns itself with `daemon` in a detached process session (`Setsid: true`). Meanwhile `cmd/gotato-run` and any future standalone headless daemon stay free of `window/` and the UI toolkit, checked by `boundary_test.go`.
- **Unified HTTP + SSE transport:** Clients speak HTTP/1.1 + JSON + SSE (with resumable `after_seq` event streams) over a per-PID Unix domain socket (`~/.gotato/run/daemon-<pid>.sock`, mode `0600`) on the local machine and HTTPS with auth on a server, reusing `adapter/http` and differing only in `DialContext` and auth. Closing or restarting the window detaches without disturbing active Runs, and reopening reattaches cleanly.
- **Zero-downtime local upgrade:** Reusing Gotato Runtime's multi-instance primitives (`Store` as source of truth, `Liveness` and `Claim`/`Epoch`), an upgraded UI Client immediately starts a new Daemon for new or idle Sessions while the old Daemon finishes its Runs and ends with its last lease. Until then the new Daemon forwards each request for a Session that runs in the old one to the old one's socket, so every Client talks to one Daemon.
- **Thermodynamic eviction and lease-based exit:** An idle Session leaves memory automatically (`Set Aside` — zero goroutines, zero retained memory, Record whole on disk) once it has been idle as long as its provider keeps the prompt cache. The Daemon holds a lease for each connected Client, active Run or Sub-agent, active background task, or active listener/scheduler, and exits cleanly (`0 MB`) after a short grace period once all leases expire.

---

## Not chosen

- **Single-process window and harness sharing one fate:** A UI crash or upgrade kills running Sessions, and local versus remote clients would diverge.
- **One fixed global Unix socket path:** Replacing the binary on upgrade requires forcefully terminating the running daemon or coordinating complex socket handoffs while Runs are active.
- **The old Daemon drains on an upgrade:** A drain stops a Run that does not settle within its time limit, so an upgrade would cut a long task short.
- **Each Client follows a Session to the Daemon that runs it:** The window, the headless command and every later Client would each carry the same routing.
- **A warm Session waits for a cold provider cache, and holds a lease:** A provider's cache follows the request, which is built again from the Record, so a Session held in memory keeps nothing warm.
- **Always-on OS service (`launchd` / `systemd`):** Holds background memory even when no Sessions or Clients are active and requires platform-specific installation hooks outside one Go binary.

---

## Consequences

- Window restarts, crashes, and upgrades never terminate active Runs, and the local desktop UI and remote clients share one protocol from day one.
- `apps/desktop` needs an HTTP + SSE client over Unix sockets and HTTPS, plus socket discovery and self-spawn logic for `cmd/gotato-desktop`.
- An old Daemon runs old code until its last Run and its last background task end.
- `harness/` owns Safe-Point draining of a planned stop and lease tracking so the Daemon never leaks background idle memory.
