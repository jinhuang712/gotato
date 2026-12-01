# 012. The providers are a module of their own, and a person's choices are the harness's

Decided: 2026-12-01

---

## The problem

Two packages of the harness held three things that change for three reasons: what the world's providers are and how a connection to one is built, which changes whenever a provider does; one person's keys and choices in two files on this machine; and what the window shows of both. The harness's own package called them directly and handed them a directory to read keys from, so a Session could not run where keys are not files, and no other program could use the catalog.

---

## The choice

- **The module `llm` knows the providers.** `llm/catalog` is the catalog of [010](010-a-catalog-supplies-the-models-and-plain-files-hold-the-choices.md), and `llm/provider` builds a model from a catalog entry, a key and a model's name and effort. It imports the runtime's `core` and `model` and nothing else of the repository, `llm/provider` reads no file, and a test in the module holds both.
- **The package `harness/accounts` holds one person's choices:** the key file and the choices file, read and written, which models are shown and which is the default, and the values the window shows.
- **The harness asks for models through an interface it declares,** and the assembly of a desk gives it `accounts`. The harness's own package imports neither `llm` nor `accounts`.

---

## Not chosen

- **The catalog in the runtime's module.** Only some of its users need a list of providers, and a team with its own gateway would carry one it never reads.
- **The wire APIs in `llm` too.** The runtime's own tests use them, and they are generic where the catalog is knowledge of particular providers.
- **Types shared with `contract`.** The module would know the desktop app; it declares its own rates and facts, and `accounts` maps them.

---

## Consequences

- A program that needs a model call imports `core`, `model` and, for the catalog, `llm`.
- `llm` needs Go 1.27 for the streaming JSON decoder it reads the catalog with.
- A Prompt reads the two files twice where it read them once.
- A harness on a server gives the same interface another source of keys.
