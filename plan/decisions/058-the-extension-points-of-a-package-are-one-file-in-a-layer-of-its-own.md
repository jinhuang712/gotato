# 058. The extension points of a package are one file, in a file layer of its own

Decided: 2026-11-27    Status: current

## The problem

The interfaces a team implements to plug its own code into Gotato were declared across the files of each package: twelve Seams in ten files of the core, nine in five files of `record`, and the six stages of an Extension in two more. No place listed them, so a reader could not see what is replaceable, and a new exported interface could appear without anyone deciding that it is an extension point. The exported names grew from 880 in 0.2.0 to 1,028, and nothing told an extension point, which is meant to be there, from a name that is not.

## The choice

Each shipped package declares its extension points in one file, `extensions.go`, with the values they are given: its Seams, and in the core the six stages of an Extension. Where a package layers its files (`gotato`, `record`, `store`), that file is a layer of its own right above the values, so every file above it may name an extension point and the file-layer rule stays as it is. `gotato/extensionpoints_test.go` fails when an exported interface, or an exported function type that is not an Option, is declared in another file and is not listed there with the reason it is not an extension point. The code that runs the stages of an Extension is mechanism, in `gotato/extensionset.go`.

## Not chosen

- **A table of the extension points in one Go file, with the declarations left where they were.** It needs no move, and it is a second list to keep beside the code; with the file, the declaration is the list.
- **One file with exceptions for `gotato` and `record`.** Their Seams sat in several file layers, so 21 of the 30 Seams would have been exceptions.
- **One file, with the file-layer tests relaxed for it.** A check loosened for one file stops meaning what it says.
- **A package of its own for every extension point.** An interface is declared where the layer that calls it can import it, so one package for all would pull every value they name below the core, and `gotato.Model` would change its name for every user.
- **Two files, `seams.go` for the Seams and `extensions.go` for the stages.** It follows the two terms of the glossary, and it leaves two places to look; the glossary gains the term Extension point for both instead.

## Consequences

A reader finds what a package lets a team plug into in one file, and a new extension point is added there on purpose, in review. A value that an extension point is given lives beside it, not in the file of its mechanism: `ModelContext`, `ContextSnapshot`, `ContextBlock`, `ToolSetSpec`, `Capabilities`, `PendingTurn` and `TurnPrepared` in the core, `RecapRequest` and `MergeRequest` in `record`. The file named for a thing no longer declares its interface, so `tool.go` holds a Tool's values and `extensions.go` holds `Tool`. In `record` the extension points sit below the Record, so a file of the Record layer may name a compaction Seam and the file-layer test does not object; the test still keeps the code of compaction above the Record.
