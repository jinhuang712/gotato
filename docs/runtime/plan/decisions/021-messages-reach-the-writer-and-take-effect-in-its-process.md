# 021. Steer lands at a Turn boundary, Interrupt and Stop at once, and a late message starts a new Run

Decided: 2026-10-16

## The problem
A Session's messages reach its writer through the load balancer's hash, so each kind can take effect in the writer's own process. The question is what happens to a message that arrives during a Run, and whether it waits in the store.

## The choice
Steer takes effect at a Turn boundary. Interrupt and Stop take effect at once. A message that arrives after a Run has ended starts a new Run, and so does one a failed Run left queued. Nothing waits in the store.

## Not chosen
- Queue every message in the store first: it survives the writer's death, but costs a write per message and a writer that polls the store.
- Reject a message while a Run is going: the simplest, but a caller cannot steer or stop a Run.
- Drop the messages a failed Run leaves, as a stopped Run's are dropped: a failure is not the person saying stop, and a queued message is an instruction already given. Three other agent tools read on 2026-12-02 send it too, and hand it back only on a stop.

## Consequences
The behavior is the same as one instance. A message accepted but not yet committed is lost if the writer dies, and the caller sends it again. For a message that reaches an instance that is not the writer, see [037](037-when-the-hash-missed-the-answer-names-the-writer.md).
