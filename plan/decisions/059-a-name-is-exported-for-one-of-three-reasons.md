# 059. A name is exported for one of three reasons

Decided: 2026-11-27    Status: current

## The problem

Gotato calls itself minimal, and its exported names grew from 880 in 0.2.0 to 1,028. The rule so far took a name back when nothing was found to use it, so a name stayed whenever someone might use it one day: the calls that tie a Writer to its Instance stayed for a team that writes its own host, and the checks of the store suite without `testing` stayed for a tool nobody had written.

## The choice

A name is exported only when it has one of three reasons: it is an Extension or a value an Extension is given; a user calls it to run or host an Agent; or it is data a user reads, such as an Event, a kind, a status, a reason or an error. A name with none of the three is unexported, and one that only another layer of Gotato calls goes through `internal/hostlink`, as decision 057 began. On 2026-11-27 this took back 41 names and 6 settings, to 987 and 75.

## Not chosen

- **Keep what may be used one day.** Every exported name is a promise that a release cannot take back without a break, and a use nobody has asked for is not a reason.
- **Take back the Event types' `MarshalJSON` too.** They repeat `gotato.MarshalEvent`, and without them `json.Marshal(event)` drops `kind` in silence; they are how the data a user reads keeps its form.
- **Count the data apart and call the rest the API.** It would make the number smaller and change nothing a user learns.

## Consequences

What is exported can be read as three lists, and a new name states which one it joins. A second host of Gotato Sessions, or a tool that checks a store outside `go test`, cannot be written against the public API today; when one is asked for, the name it needs is exported with that use as its reason. The stored-document types of `profile` stay, because a service writes its definitions with them, and so do the parts of a Compactor and the stages of the Loop, because they are Extensions. Most of the names that are left are data: an Event type comes with a kind constant and two or three methods, so the 49 Event types are about a quarter of the count.
