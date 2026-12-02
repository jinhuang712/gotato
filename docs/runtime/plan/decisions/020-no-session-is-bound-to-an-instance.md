# 020. No Session is bound to an instance, and many instances behave like one

Decided: 2026-10-16

## The problem
Instances come and go, a deploy should lose no work, and placing Sessions is the job of the load balancer and the autoscaler.

## The choice
- **Any instance serves any Session**: an idle Session is taken over wherever its request lands, and a busy one is waited for, up to a bound.
- **One instance's behavior is the spec**, and the few places where many instances differ are part of the contract, listed in [FEATURES.md → F9: Many instances](../../FEATURES.md#f9-many-instances).
- **A refusal is a safety valve, not a balancer**: an instance refuses a new Session only past a hard limit on its active Sessions, before anything is loaded, and marks the refusal "not run".
- **A drain finishes before it disconnects**: the instance stops taking new Sessions, lets every Run finish, save and release its claim, and only then closes its streams.

## Not chosen
- Keeping a Session on the instance that activated it: instances come and go.
- Gotato spreading load itself: a placement service of its own, which [024](024-gotato-builds-no-infrastructure.md) rules out.
- Closing connections or canceling Runs first in a drain, or a takeover of a Session the draining instance is using: a deploy would lose work, and a takeover would fence a Run about to be saved.

## Consequences
Any instance can serve any request, and a deploy loses at most the step in flight. A message that misses the writer is answered by the writer's name ([037](037-when-the-hash-missed-the-answer-names-the-writer.md)).
