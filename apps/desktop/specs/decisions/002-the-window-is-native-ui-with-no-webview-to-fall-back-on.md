# 002. The window is native UI with no webview to fall back on

Decided: 2026-11-29

---

## The problem

The UI toolkit, MyGo, can show a window as native UI drawn by Go or as a web page in the system's webview, and one app can mix both. Its first release was on 2026-09-27, and nobody has measured a long conversation in its native UI. A part of the window may fail its check.

---

## The choice

Every part of the window is native UI. A part that fails its check is fixed until it passes, with no date at which the fixing stops. The fix is one of 3, picked by where the fault lies: Gotato Desktop builds the part itself, the toolkit takes a fix upstream, or `apps/desktop` keeps a fork of the toolkit.

---

## Not chosen

- **A webview for the part that fails**: It was the cheapest way out, because the toolkit and the binary stay the same. It was refused because a way out that exists gets used. Each web page in the window brings back the weight native Go UI exists to remove.
- **Another toolkit when a check fails**: It repeats the judgement of the window from the start, with a toolkit nobody has looked at.
- **A review after two weeks on one failing check**: It would have forced one stop to think again. It was refused in favor of fixing until the check passes.

---

## Consequences

- The checkpoint that judges the window has no way to end but passing, so it can last long.
- `apps/desktop` may come to own UI parts or a fork of the toolkit, and the toolkit released 83 versions in its first 51 days.
- Rich text, code highlighting and input methods are owned here wherever the toolkit falls short.
