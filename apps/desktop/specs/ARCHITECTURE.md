# Gotato Desktop — Architecture

Gotato Desktop is a Client of the harness, whose architecture is in [docs/harness/specs/ARCHITECTURE.md](../../../docs/harness/specs/ARCHITECTURE.md). `cmd/gotato-desktop` opens the window, which finds the Daemon or starts it, and `cmd/gotato-desktop daemon` runs the harness's Daemon on a desk. This page holds the app's own packages, what the window owns, and how it is tested.

## Packages

| Package | Holds |
|---|---|
| `timeline` | The pure fold of a Session's Events into what a Client shows: items, the Run and its Activity, the semantic state, the queue, the ledger and the Context |
| `window` | The native views, built on `timeline` and one `Backend` interface that `harness/client` fills |

## Ownership

| Layer | Location | Owns | Must not own |
|---|---|---|---|
| **Client Window** | `window/` | Native Go UI views (`mygo/ui`), scroll/selection state, composer draft, SSE reconnect UI, projection of streamed + settled events | Tool execution, MCP connections, Session ownership, config parsing |

## Testing architecture

- **Offscreen window tests (`window/*_test.go`):** Driven by `ui.NewTester` against a fake `Backend` and a channel-backed `post` queue so UI tests run deterministically without opening a window. On Linux they draw text with Pango and Cairo, which a desktop has and a bare container lacks; with those they passed in a Linux container on 2026-12-03 (`scripts/linux-check.sh`), CI runs them there, and they have not run on Windows. Snapshot tests draw each screen in both appearances and write PNG files when `GOTATO_SNAPSHOT_DIR` is set.
- **End-to-end test (`e2e_test.go`):** One offscreen window on a real Daemon over a Unix socket, with a scripted model and the real tools: a task is typed, a file changes on disk, a second window reattaches, and a second Daemon lists the conversation from disk.
- **Frame probe (`screen_test.go`, `scripts/desktop-frames.sh`):** With `GOTATO_SCREEN` set, the real program runs as a Daemon and as a window on the machine's screen, on a temporary home with a fake provider. A build with the `e2e` tag is driven through the toolkit's automation socket, and `MYGO_FRAME_STATS` logs each frame while a reply streams and while a conversation of 1,000 messages scrolls ([M5: Frame time while a reply streams](../plan/GOALS.md#m5-frame-time-while-a-reply-streams), [M6: Frame time while a long conversation scrolls](../plan/GOALS.md#m6-frame-time-while-a-long-conversation-scrolls)). `GOTATO_SCREEN_HOME` makes a directory a home that holds that conversation, for a person to look at in the window. Cross-module benchmarks and competitor CLI runs live in `/eval/` ([GOALS.md](../../../docs/harness/plan/GOALS.md)).
