# 058. The Extensions of a package are one file, in a file layer of its own

Decided: 2026-11-27    Status: current

## The problem

The interfaces a team implements to extend Gotato were declared across the files of each package: eighteen in twelve files of the core, nine in five files of `record`. No place listed them, so a reader could not see what Gotato lets a team extend, and a new exported interface could appear without anyone deciding that it is an Extension. The exported names grew from 880 in 0.2.0 to 1,028, and nothing told an Extension, which is meant to be there, from a name that is not. The glossary also had two words for them, an Extension for the six that wrap the Loop and a Seam for those that replace a default.

## The choice

An Extension is anything Gotato lets a team extend with its own code, and the glossary has that one word. Each shipped package declares its Extensions in one file, `extensions.go`, with the values they are given. Where a package layers its files (`gotato`, `record`, `store`), that file is a layer of its own right above the values, so every file above it may name an Extension and the file-layer rule stays as it is. `gotato/extensions_test.go` fails when an exported interface, or an exported function type that is not an Option, is declared in another file and is not listed there with the reason it is not an Extension. The code that runs the Extensions of the Loop is mechanism, in `gotato/extensionset.go`.

## Not chosen

- **A table of the Extensions in one Go file, with the declarations left where they were.** It needs no move, and it is a second list to keep beside the code; with the file, the declaration is the list.
- **One file with exceptions for `gotato` and `record`.** Their Extensions sat in several file layers, so most of them would have been exceptions.
- **One file, with the file-layer tests relaxed for it.** A check loosened for one file stops meaning what it says.
- **A package of its own for every Extension.** An interface is declared where the layer that calls it can import it, so one package for all would pull every value they name below the core, and `gotato.Model` would change its name for every user.
- **Two words, and a third for both.** A Seam, an Extension and an extension point are three names where a reader needs one: what can be extended.

## Consequences

A reader finds what a package lets a team extend in one file, and a new Extension is added there on purpose, in review. A value that an Extension is given lives beside it, not in the file of its mechanism: `ModelContext`, `ContextSnapshot`, `ContextBlock`, `ToolSetSpec`, `Capabilities`, `PendingTurn` and `TurnPrepared` in the core, `RecapRequest` and `MergeRequest` in `record`. The file named for a thing no longer declares its interface, so `tool.go` holds a Tool's values and `extensions.go` holds `Tool`. In `record` the Extensions sit below the Record, so a file of the Record layer may name an Extension of compaction and the file-layer test does not object; the test still keeps the code of compaction above the Record.
