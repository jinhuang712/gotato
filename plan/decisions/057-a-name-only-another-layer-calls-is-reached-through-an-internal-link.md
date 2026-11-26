# 057. A name only another layer of Gotato calls is reached through an internal link, and a name nothing calls is gone before 0.3.0

Decided: 2026-11-27    Status: current

## The problem
0.3.0 freezes the API, and the shipped packages export 1,055 names against 880 in 0.2.0 ([B13: What a user learns](../GOALS.md#b13-what-a-user-learns)). Some are exported only because another layer calls them: when the Store moved out of the Record's package, the Writer's calls on a Record (`StartWriting`, `Attach`, `TakeOver`, `Reclaim`, `Release`, `TakePending`, `Stored`, `View`, `FromLoaded`) became methods and functions of `record`, and `record` and `store` stamp Events with three core functions. A library user sees them, can call them out of order, and each would be contract (decision 010: Gotato is a light library with a versioned contract). Others have no caller at all, or repeat another name.

## The choice
- **A name only another layer calls goes through an internal link**, as decision 048 (host plumbing leaves the public API) did for the host: the owning package sets a function value in `init`, and the calling package asserts its type once at load. The Writer's calls go through a new `internal/recordlink`; `WithNumber`, `WithSession`, `WithoutBody`, `QueueNotice`, `SubscribeVerify` and `SubscribeLabelFilter` join `internal/hostlink`; `NewID` moves to `internal/text`.
- **A name nothing calls, or one that repeats another, is deleted or unexported**: `Session.WaitForIdle`, `ModelContext.Clone`, `Queued.Number`, `StopReasonCanceled`, `record.InspectSession`, the `record.FindSpilled` function, `AutoCompactor.Pending`, and, unexported, `Record.FindSpilled`, `CommittedMessages`, `MergeRequest.Numbers` and `model.RequestHeaders`.
- **A name a user sees and relies on stays for now**, even where it may go: the Events' `MarshalJSON`, profile's typed errors and stored-document types, the store's options for hosts, storetest's `Check…`, two MCP settings, the compaction parts with one implementation, and the context stages beside `ContextBuilder`. Each is a question of design with its own entry in [TODO.md](../TODO.md).

## Not chosen
- Keep the Writer's calls exported, under a "for stores" heading: still contract and still callable.
- One package for the Record and the Store: the Record must not know how it is saved (decision 050: each package is one layer named for its job).
- Hide the store's options for hosts as well: a team that writes its own host needs them, and their docs say they are for hosts.
- Decide the visible names before 0.3.0: each changes what a user's code does, and a 0.x release may break them later with an entry.

## Consequences
The shipped packages export 1,028 names, from 1,055. A store adapter is unaffected: it returns `record.Entry`, `record.Header` and `record.Loaded`. A program that called one of the removed names reads the CHANGELOG entry for what to use. A test outside `record` that rebuilds a Record from a load asserts `recordlink.FromLoaded` once, as `store` does. A second writer of Records, if one is ever written, would make `recordlink` its public package.
