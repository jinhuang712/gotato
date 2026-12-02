# Designs

The window is a Client of the harness, and the seven guidelines of the harness, in `docs/harness/DESIGNS.md`, hold for it. One guideline is the window's own. It is a question asked of every requirement before code is written; reversible engineering choices live in decision records, and internal mechanics live in specs.

**How Gotato Desktop is built**

8. **One zero-cgo binary and a native window:** One pure-Go executable serves both the native window Client (no webview, HTML, or JavaScript) and its local Daemon.

## 8. One zero-cgo binary and a native window

Gotato Desktop builds as a single zero-cgo executable whose default mode launches the native MyGo window Client (with no webview, HTML, or JavaScript) and spawns itself as the background Daemon when no local Daemon answers. Headless runner entry points share the exact same Go module without linking UI dependencies, keeping one codebase and one toolchain across platforms while fixing any failing text, selection, or IME behavior natively in Go.

It costs owning every rich-text layout, code block, selection range, and Chinese input-method quirk directly in Go rather than delegating to a browser engine.

**Ask:** Does this compile in one zero-cgo Go binary and draw every screen element natively without embedded web views?

- **Stance:** [5. How native must the desktop client be?](PHILOSOPHY.md#5-how-native-must-the-desktop-client-be)
- **Decisions:** [002](plan/decisions/002-the-window-is-native-ui-with-no-webview-to-fall-back-on.md) native UI with no webview fallback; [004](../../docs/harness/plan/decisions/004-one-go-module-until-someone-outside-imports-the-harness.md) one Go module; [005](../../docs/harness/plan/decisions/005-client-daemon-separation-with-single-binary-self-spawn.md) single-binary self-spawn.
- **How it works:** [UIUX.md](specs/UIUX.md).
