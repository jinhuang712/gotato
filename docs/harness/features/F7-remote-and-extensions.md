# F7: Remote and extensions

```text
F7: Remote and extensions
├── F7.1: Local and remote Sessions in one window — unified HTTP + SSE Client–Daemon transport
├── F7.2: Extensions in Go and UI boundaries — Go extensions plus mid/long-term declarative UI extension boundaries
└── F7.3: The harness on a server — the same service as on a desk, with no window and no machine of one person assumed
```

This group extends the harness beyond a single Daemon on a desk and beyond built-in Go tools. Thanks to Client–Daemon separation ([005](../plan/decisions/005-client-daemon-separation-with-single-binary-self-spawn.md)), the HTTP + SSE transport needed for remote Sessions is built from the start. Teams that run agents on servers and developers who extend the harness are among the people it serves, so a server and extensions are part of the plan; routing across several nodes comes after one server works.

---

## F7.1: Local and remote Sessions in one window

Because the native desktop window (`window/`) already acts as a pure Client talking HTTP/1.1 + JSON + SSE (`after_seq`) to local per-PID Unix sockets via `adapters/http`, adding a remote Daemon or cloud cluster endpoint differs mainly in `DialContext` (HTTPS + authentication) and connection management. The person works with long-running server Sessions beside local Sessions inside one interface.

- **Stance**: [1. Is a harness an app or a service cluster?](../PHILOSOPHY.md#1-is-a-harness-an-app-or-a-service-cluster)
- **Design**:
  - [7. Gotato Runtime through its public API only](../DESIGNS.md#7-gotato-runtime-through-its-public-api-only)
  - [1. The Client never owns execution](../DESIGNS.md#1-the-client-never-owns-execution)
- **Why**:
  - [005: Client–Daemon separation with single-binary self-spawn](../plan/decisions/005-client-daemon-separation-with-single-binary-self-spawn.md)

**Stories** (1):

- The person starts an extensive task on a remote server cluster and watches its live stream, progress, and Overview sidebar smoothly from the native laptop window.

---

## F7.2: Extensions in Go and UI boundaries

A developer extends the harness with Go services, custom tools, or custom structured rendering components. Until the extension host is built, and its shape is still open, Skills (`F4.2`) and MCP (`F3.5`) keep declarative, versioned boundaries so mid/long-term custom UI extensions (such as custom component payloads emitted into the timeline) can plug in cleanly without embedding a webview or rewriting native view contracts.

- **Stance**: [1. Is a harness an app or a service cluster?](../PHILOSOPHY.md#1-is-a-harness-an-app-or-a-service-cluster)

**Stories** (1):

- A developer packages a tool of their own as an extension, and it starts when a Session first uses it and stops after its last one, with no restart of the Daemon.

---

## F7.3: The harness on a server

A team runs the harness on a server, where it serves the same routes with the same tools, rules and skills as on a desk, and assumes no window and no machine of one person.

- **Stance**: [1. Is a harness an app or a service cluster?](../PHILOSOPHY.md#1-is-a-harness-an-app-or-a-service-cluster)
