# 027. Instances coordinate through the store's conditional writes, with one liveness row each

Decided: 2026-10-16

## The problem
Clocks drift, processes pause, and an instance can die in the middle of a Run. Two instances must never write one Session, and coordination must need nothing a team does not already run.

## The choice
- **Every append is conditional on its position**: the store accepts a write only to a free position, and a claim is itself an Entry, so a writer that lost its claim always writes to a position that is taken.
- **Liveness is one row per instance**, timed by the store's clock: when a dead instance's row expires, every claim it held ends at once.
- **A conflict is found before the model is called**: a writer writes each model call before it makes it, and checks that its own row was renewed in time.

## Not chosen
- Timeouts and timing, or an epoch compared beside each append: clocks drift and processes pause, so only a check inside the write itself stops a writer whose claim was taken.
- A coordination service such as etcd, ZooKeeper or Redis: a team already runs a database, and a second system is infrastructure Gotato does not add.
- A heartbeat per Session, or a comparison of the instances' own clocks: the store's clock is the only one every instance shares.
- Finding out after a Turn that it cannot be committed: a Turn costs money and seconds.

## Consequences
A deploy or a crash loses at most the step in flight, and a Session never has two writers. One case is beyond any check: an instance paused for longer than its row lives may send one request when it wakes, and its result can never be written. The claim itself is [019](019-one-writer-per-session-claimed-in-the-store.md).
