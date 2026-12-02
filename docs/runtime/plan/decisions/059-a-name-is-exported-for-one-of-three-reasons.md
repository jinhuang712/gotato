# 059. A name is exported for one of three reasons

Decided: 2026-11-27

## The problem
The exported names grew from 880 in 0.2.0 to 1,028, because the rule so far took a name back only when nothing was found to use it, so a name stayed whenever someone might use it one day.

## The choice
A name is exported only when it has one of three reasons: it is an Extension or a value an Extension is given; a user calls it to run or host an Agent; or it is data a user reads, such as an Event, a kind, a status or an error. A name with none of the three is unexported, and one that only another layer of Gotato calls goes through `internal/hostlink`. On 2026-11-27 this took back 41 names and 6 settings, to 987 and 75.

## Not chosen
- Keep what may be used one day: every exported name is a promise that a release cannot take back without a break.
- Take back the Event types' `MarshalJSON` too: without them `json.Marshal(event)` drops `kind` in silence.
- Count the data apart and call the rest the API: the number gets smaller, and nothing a user learns changes.

## Consequences
What is exported can be read as three lists, and a new name states which one it joins. A second host of Gotato Sessions cannot be written against the public API today; when one is asked for, the name it needs is exported with that use as its reason.
