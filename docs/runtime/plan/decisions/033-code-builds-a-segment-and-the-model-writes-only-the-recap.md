# 033. Code builds a Segment, and the Agent's own model writes only the Recap

Decided: 2026-10-19

## The problem
A Segment should keep what code can keep exactly, and a model that summarizes a whole stretch can lose it. The request that asks for the Recap should be cheap, and the text Gotato writes into the conversation must not be something a user, a tool or the model can forge.

## The choice
- **Code builds the Segment**: the user's messages and each Run's final reply stay word for word, one reference stands for the tool calls between them, and reasoning, intermediate text and tool results are left out. With no Recap, a line for each call stays instead.
- **The model writes only the Recap**, which comes last, so a mistake by the model cannot damage the rest.
- **The Agent's own model writes it, on the cached prefix**: the request is the Context the next model call would send, with one plain user message that asks for the Recap.
- **A Recap that fails does not stop the compaction**: the Segment is kept without one.
- **Gotato writes four tags into the conversation** (`<system:kind>` around a notice, `<segment>`, `<tool_calls>`, `<recap>`), and any text that imitates one is escaped.

## Not chosen
- Code alone, with a line for each tool call and no Recap: the model knows what it called and not what it found, so it opens the results again. A real model in one long Run opened 183 of them, compacted 41 times and did not finish the work, where with the Recap it opened 5 and finished.
- Asking a model to summarize the whole stretch: what the user said is no longer exact.
- A separate model, or a request built only to summarize: a different cache, so the whole prefix is read at full price.
- A notice that carries a summary of the history: a notice tells the model a fact of the moment, and a compacted stretch of history is something else.

## Consequences
A mistake by the model costs a Recap and never the conversation, and the Recap request reads the cache. The detail of what is kept and how it fails is in [FEATURES.md → F5: Compaction](../../FEATURES.md#f5-compaction).
