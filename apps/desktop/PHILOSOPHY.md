# Philosophy

The window is one client of the harness, and the stances of the harness hold for it. This document answers the one first-principles question that is the window's own.

## 5. How native must the desktop client be?

**Native all the way: one zero-cgo Go binary draws its own window, with no browser engine to fall back on.**

Every desktop agent app that keeps an embedded webview ends up putting complex rendering — rich Markdown, code blocks, cross-paragraph selection, smooth virtualized lists — back inside Chromium or WebKit. That restores the gigabyte memory footprint and multi-process sprawl we built Gotato Desktop to leave behind.

**The other side.** The UI toolkit (MyGo) is young, and native text selection, syntax highlighting, and Chinese input-method composition are genuinely hard to build without a DOM. Keeping a webview fallback inside hard views would ship a polished screen months sooner.

**What it costs.** When a native widget, scroll path, or input-method case fails its check, there is no browser escape hatch; we fix it in `window/` or upstream in MyGo until it passes, even if a window checkpoint waits.
