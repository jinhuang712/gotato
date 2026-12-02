# 011. An Agent's bounds are its named tools and its Effect cap, and tool output is data

Decided: 2026-10-16

## The problem
Nobody watches each step of a cloud Session, so what it may do must be readable in one place, and neither a conversation, a Tool Result nor the model may widen it.

## The choice
- **The bounds are in the Agent's definition**: its named tools and its Effect cap. A conversation can switch off a tool, but never add one or lift the cap.
- **Every tool declares its Effect** (read, write local, write external, destructive), and silence means destructive.
- **Tool output is data**: a Tool Result reaches the model as a tool-result message tied to its call, and text that imitates one of Gotato's tags is escaped when the request is built, while the Record keeps the original.
- **The narrower answer wins**: reach comes from more Agents, not bigger ones.

## Not chosen
- Someone watching each Run, or bounds that change from one conversation to the next: not reviewable.
- Treating a tool that declares nothing as harmless: a forgotten declaration should fail closed.
- A central policy engine: a write that is safe for some arguments and not others is best judged by the code that knows them.
- Filtering what a tool returns for hostile text: a filter is a promise Gotato cannot keep.
- Growing one Agent until it is general: its bounds are then too wide to read.

## Consequences
The bounds of a Run can be read from its Agent alone ([014](014-the-effect-cap-hides-tools-above-it.md), [015](015-only-the-agent-sets-the-effect-cap.md), [005](005-no-approval-system.md)). Escaping does not make a result safe to obey: the damage is limited by the bounds a result cannot raise, so tools must be written with care.
