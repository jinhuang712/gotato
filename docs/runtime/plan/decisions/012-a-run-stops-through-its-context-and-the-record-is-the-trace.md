# 012. A Run is stopped through its context, and the Record is the trace

Decided: 2026-10-16

## The problem
A cloud Session runs with nobody watching each step. It must be stoppable at any point, and it must leave enough behind to see what it did.

## The choice
- **`context.Context` is the only cancellation**: every model call, tool call, store call and stream takes one. `Abort` stops one Run, `Drain` then `Close` one Instance, and the Run settles as `canceled` with every Turn it committed.
- **A group is the application's**: it keeps its group in `Session.Metadata`, lists the Sessions and aborts each.
- **The Record is the trace**: it holds every step as an Entry, in order, and only the Session's Writer appends to it, so neither a tool nor the model can write to it.

## Not chosen
- A cancellation mechanism of Gotato's own: Go code already cancels through `ctx`.
- A kill switch for a group of Agents inside the runtime: a group is a role, and roles belong to applications.
- A separate audit log, or a trace the Session can write to: a second copy that can drift from the Record.

## Consequences
Stopping and tracing add no mechanism of their own. Gotato has no call that stops a group, and tamper evidence is the store's job: whoever operates the store can still change a Record, and Entries are not signed.
