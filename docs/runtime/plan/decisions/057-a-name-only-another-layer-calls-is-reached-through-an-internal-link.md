# 057. A name only another layer of Gotato calls is reached through an internal link, and a name nothing calls is gone before 0.3.0

Decided: 2026-11-27

## The problem
0.3.0 freezes the API, and the shipped packages export 1,055 names against 880 in 0.2.0 ([B13: What a user learns](../GOALS.md#b13-what-a-user-learns)). Some are exported only because another layer calls them, such as the Writer's calls on a Record, so a library user can call them out of order and each would be contract; others have no caller at all.

## The choice
- **A name only another layer calls goes through an internal link**: the owning package sets a function value in `init`, and the calling package asserts its type once at load (`internal/recordlink`, `internal/hostlink`).
- **A name nothing calls, or one that repeats another, is deleted or unexported.**
- **A name a user sees and relies on stays for now**, even where it may go, and each such question has its entry in [TODO.md](../TODO.md).

## Not chosen
- Keep the Writer's calls exported, under a "for stores" heading: still contract and still callable.
- One package for the Record and the Store: the Record must not know how it is saved.
- Hide the store's options for hosts as well: a team that writes its own host needs them.
- Decide the visible names before 0.3.0: each changes what a user's code does, and a 0.x release may break them later with an entry.

## Consequences
The shipped packages export 1,028 names, from 1,055, and a store adapter is unaffected. A second writer of Records, if one is ever written, would make `recordlink` its public package.
