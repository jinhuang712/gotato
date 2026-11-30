# 010. A catalog supplies the models, and plain files hold the choices

Decided: 2026-11-30

---

## The problem

The first cut knew one provider on one wire, four model IDs written in code with a made-up context window, and one key. To show what a request cost, the person had to type each model's rates into a file. The maintainer called this layer mediocre: configuring a model must be easy, an agent must be able to do it as well as a person, and nothing may tie it to one operating system.

---

## The choice

- **A catalog supplies the facts.** The app carries a copy of the open catalog at models.dev: for each provider its wire, its endpoint and the variable that holds its key; for each model its name, context window, efforts and rates with their tiers. The Daemon refreshes its copy only when asked.
- **Plain files hold the choices.** A key is a line in `~/.config/gotato/env` under the provider's own variable, and a provider with a key is connected. `~/.config/gotato/models.json` names the default, the models to show, and any provider the catalog lacks. A person, the Settings view and an agent all write the same two files.
- **A model is named `<provider>/<model>`,** because one model is served by several providers.
- **With nothing chosen, the default is the cheapest model offered,** so a person who only wrote a key never pays for the dearest model without choosing it.

---

## Not chosen

- **Keys in the system's keychain.** It would tie the app to one operating system, and an agent could not write a key there.
- **One hand-written file of models, with no catalog.** Every name, window and rate would be typed and kept up by hand.
- **A catalog alone, with no file.** A gateway of the person's own, and their choice of what to show, would have no home.
- **Rates in a file of their own.** The catalog carries them, tiers included, and `models.json` overrides one.

---

## Consequences

- Keys are plain text in a file only its user can read.
- A refresh asks models.dev for the catalog with nothing about the person in the request; without a refresh the built-in copy serves.
- A provider whose wire is none of the runtime's three is left out of the catalog.
- [F4.1: Model and provider](../../features/F4-configuration.md#f41-model-and-provider) describes the files.
