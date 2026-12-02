# 007. The Context is a value built every Turn, which a team can replace and inspect

Decided: 2026-10-16

## The problem
The model must see a view that fits its window, and what belongs in that view depends on the application's data. A Run can outgrow the window between two Turns, so the view has to be able to change before any model call.

## The choice
The Transcript and the Context are separate values, and a `ContextBuilder` builds the Context from the Transcript on every Turn. Gotato ships full history and Compaction; retrieval and windowing are a team's own builder. One hook, a `TurnPreparer`, runs before every model call, and inspecting the Context runs the code a Turn runs.

## Not chosen
- Sending the history to the model as it is: nothing to choose, bound or inspect.
- Built-in retrieval or memory search: it depends on the application's data, which Gotato does not know.
- Preparing a Run only when it starts: a Run can outgrow the window between two Turns.
- A separate preview of the Context: a second code path that can drift from what a Turn sends.

## Consequences
A team sees what the model would receive without calling it, and replaces the builder without touching the Loop. The hook is one more stage in the Loop.
