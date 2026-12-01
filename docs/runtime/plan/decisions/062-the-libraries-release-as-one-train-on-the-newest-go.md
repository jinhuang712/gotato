# 062. The libraries release as one train, on the newest Go

Decided: 2026-12-01    Status: current

## The problem
The repository holds four modules a program imports (the root, `adapter/http`, `adapter/mcp` and `llm`) and an app. Each module carries a version, and their eight `go.mod` files named four minimum Go versions, from 1.24 to 1.27.3. Two questions had no written answer: what a version number promises across the modules, and which Go a change is written for.

## The choice
- **The four libraries are one train.** They are tagged on one commit with one number, and a library that did not change is tagged all the same, so that one number names modules that were tested together. Before 1.0 a break raises the minor number, and the next train is 0.4.0.
- **The app has a version of its own,** which names the app. It builds from the commit it is tagged on, with every library at that commit.
- **Every module needs the newest stable Go,** 1.27.4 on the day of this decision, and moves with it.

## Not chosen
- **A version for each library, raised only when it changes**: a consumer who pairs a new root with an older adapter compiles a pairing nobody tested, because Go gives every module the highest root that any of them asks for, and before 1.0 the root breaks often.
- **The app on the train**: its number would move with library releases that change nothing a person sees.
- **Each module on the oldest Go that compiles it**: `llm` reads its catalog with the streaming JSON decoder of Go 1.27, so the model layer would ask for more than the runtime, and every change would be checked with four toolchains.

## Consequences
A release tags four modules, and the notes of a library with no change say so. A program that imports any of them needs Go 1.27.4 or newer, where the root needed 1.24: the row of [C1: Footprint](../GOALS.md#c1-footprint) that set Gotato's minimum Go below the compared toolkit's no longer holds. CONTRIBUTING.md holds the steps.
