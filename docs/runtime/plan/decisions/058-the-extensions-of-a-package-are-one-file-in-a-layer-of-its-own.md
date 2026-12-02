# 058. The Extensions of a package are one file, in a file layer of its own

Decided: 2026-11-27

## The problem
The interfaces a team implements to extend Gotato were declared across the files of each package, eighteen in twelve files of the core, so no place listed them, and a new exported interface could appear without anyone deciding that it is an Extension. The glossary also had two words for them, an Extension and a Seam.

## The choice
An Extension is anything Gotato lets a team extend with its own code, and the glossary has that one word. Each shipped package declares its Extensions in one file, `extensions.go`, with the values they are given; where a package layers its files, that file is a layer of its own right above the values. A test fails when an exported interface or function type is declared in another file and is not listed with the reason it is not an Extension.

## Not chosen
- A table of the Extensions in one Go file, with the declarations left where they were: a second list to keep beside the code.
- One file, with exceptions or a relaxed file-layer test: a check loosened for one file stops meaning what it says.
- A package of its own for every Extension: it would pull every value they name below the core, and `gotato.Model` would change its name for every user.
- Two words, and a third for both: a reader needs one name for what can be extended.

## Consequences
A reader finds what a package lets a team extend in one file, and a new Extension is added there on purpose, in review. The file named for a thing no longer declares its interface: `tool.go` holds a Tool's values, and `extensions.go` holds `Tool`.
