# 006. The request is laid out for the provider's cache, and a change is appended

Decided: 2026-10-16

## The problem
A provider serves the part of a request it has seen before from its prompt cache, at a fraction of the price, but only while every byte of that part is the same. A prefix that moves, a timestamp in the prompt or a changed tool list makes the provider read the whole history again at full price.

## The choice
Stable content comes first and growing content last: the instruction, then the tools sorted by ID, then the Transcript. Nothing that changes every Turn enters the request, and a change is told at the end instead of rewritten at the top. The core marks where a provider may cache in neutral marks that each wire API maps to its own form, one cache key serves a Session and its Forks, and the retention is set where the provider is configured.

## Not chosen
- An order by time or by kind: one Turn's prefix is no longer the next Turn's.
- A dynamic system prompt, or the current time in every request: never cached, and a fact the model needs now comes from a tool it calls.
- Rewriting the instruction or the tool list at the top when it changes: the provider reads the whole history again. Appending such a change is kept in [FEATURES.md → Later](../../FEATURES.md#later-if-needed).
- One provider's cache syntax in the core: the core is tied to one vendor.
- A cache key per request or per instance: a provider that keys its cache would serve one conversation from many caches.
- A retention on each Agent, or one value for every provider: how long a cache lives belongs to the provider, and the values differ.

## Consequences
Every request is the one before with new content after it, so the provider serves most of it from its cache, on whichever instance sends it ([DESIGNS.md → 2](../../DESIGNS.md#2-a-request-only-grows-at-its-end)). A change to an Agent's instruction in the middle of a Session is the one place the top still moves.
