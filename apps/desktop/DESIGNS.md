# Designs

A person's request and a model's replies go in. Finished work and a kept conversation come out. Between them sit a window, a harness with no window and Gotato's runtime.

Gotato Desktop (`apps/desktop`) is designed around 6 guidelines:

1. **Gotato through its public API only**: `apps/desktop` imports nothing internal to the runtime library.
2. **One binary and a native window**: Go draws every pixel with none of these: cgo · a webview · HTML · JavaScript.
3. **The harness has no window**: Everything an Agent needs works with no UI loaded.
4. **Configuration changes between Runs**: A change counts from the next Run by itself and never inside one.
5. **Keeping and holding are apart**: What the person keeps and what memory holds are decided separately.
6. **One more Session costs a goroutine**: A new Session starts no process and shares what it can with the others.

---

## 1. Gotato through its public API only

`apps/desktop` lives in the Gotato monorepo as a Go module of its own with `replace github.com/jinhuang712/gotato => ../..`, and `boundary_test.go` forbids any package under `apps/desktop` from importing a package under `gotato/internal/`. What the runtime should provide and does not is fixed in the root module by the runtime's own rules (`../../AGENTS.md`). `apps/desktop` holds no workaround for such a gap, and builds only what belongs to an application.

The cost is keeping the boundary clean even when a shortcut in `internal/` sits in the same checkout.

**Ask**: Can this be built on Gotato's public API alone?

- **Stance**: [How does the desktop app stay outside the runtime library?](PHILOSOPHY.md#how-does-the-desktop-app-stay-outside-the-runtime-library)
- **Decisions**:
  - [001: The desktop app and harness live in the Gotato monorepo](specs/decisions/001-the-desktop-app-and-harness-live-in-the-gotato-monorepo.md)

---

## 2. One binary and a native window

Gotato Desktop ships as one Go binary built with no cgo, and its window is native UI that Go draws. No part of the window is a web page. A part that fails its check is fixed in `apps/desktop` or in the toolkit until it passes.

The cost is every part that a browser engine would have given for nothing, such as rich text and code highlighting.

**Ask**: Can Go draw this itself?

- **Stance**: [How native must the app be?](PHILOSOPHY.md#how-native-must-the-app-be)
- **Decisions**:
  - [002: The window is native UI with no webview to fall back on](specs/decisions/002-the-window-is-native-ui-with-no-webview-to-fall-back-on.md)

---

## 3. The harness has no window

The tools, the skills, the rules and the configuration live in the harness, and the harness imports neither the window's code nor the UI toolkit. A command with no window (`cmd/gotato-run`) runs the same harness, and its binary holds no UI toolkit. Both rules are checked by `boundary_test.go`.

The cost is that state the window would like to own, such as which Sessions are open, has to live below it.

**Ask**: Does this still work with no window?

- **Stance**: [Where does the harness run?](PHILOSOPHY.md#where-does-the-harness-run)
- **Decisions**:
  - [003: A headless command and no terminal UI](specs/decisions/003-a-headless-command-and-no-terminal-ui.md)
  - [004: One Go module until someone outside imports the harness](specs/decisions/004-one-go-module-until-someone-outside-imports-the-harness.md)

---

## 4. Configuration changes between Runs

A changed skill, rule or MCP server takes effect at the next Run with no action from the person. Inside a Run the configuration is one snapshot that never changes, so the front of each request stays the same from one Turn to the next.

The cost is that a change made while a Run goes waits for the next one, and the first request after a change may read nothing from the provider's cache.

**Ask**: Does this change anything a Run already started with?

- **Stance**: [What does a change of configuration ask of the person?](PHILOSOPHY.md#what-does-a-change-of-configuration-ask-of-the-person)

---

## 5. Keeping and holding are apart

Open, Done and Archived say what a conversation means to the person. Whether it sits in memory is the runtime's business. No state of a conversation exists to give memory back, and no way of keeping a conversation holds memory while it idles.

The cost is that the person cannot force memory back by hand.

**Ask**: Does the person have to do this to save memory?

- **Stance**: [Who frees the memory of a finished conversation?](PHILOSOPHY.md#who-frees-the-memory-of-a-finished-conversation)

---

## 6. One more Session costs a goroutine

Every Session of one harness runs in the same process. Starting one starts a goroutine and nothing else: no process, no second copy of a tool and no second connection to an MCP server that another Session already uses. A Session that waits holds no goroutine at all.

The cost is that the Sessions share a fate. A fault that brings the process down stops all of them at once, and a tool that misbehaves can disturb its neighbors.

**Ask**: Does one more Session start anything but a goroutine?

- **Stance**: [Is a harness an app or a service?](PHILOSOPHY.md#is-a-harness-an-app-or-a-service)
