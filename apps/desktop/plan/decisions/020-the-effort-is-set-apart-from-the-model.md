# 020. The effort is set apart from the model

Decided: 2026-12-09

---

## The problem

The composer had one button for the model and the effort (`Sonnet 5.5` `High` `▾`). Its panel listed the models, then a segmented control of the efforts under them. The maintainer found the segmented control under a list of models generic, and wanted the effort set apart from the model. The button also named no provider, so a model two providers offer read the same from both.

---

## The choice

The maintainer picked, from options drawn side by side in the window's own type:

- The footer holds two buttons: the model, then the effort. Each opens its own menu, and the model's panel lists the models and nothing else.
- The model decides the efforts. The effort's menu lists only the efforts the chosen model takes, and the button is absent for a model that takes none.
- The model's button names the provider before the model, with a slash between them (`Anthropic / Sonnet 5.5`), as the model's ID does (`<provider>/<model>`). The provider shows also when one alone is connected, so the button keeps its width when a second one is.
- Neither button has a chevron. The ground under the pointer says a button opens.
- Since later on 2026-12-09, the effort's word is muted and leans `4°` to the right, so that it reads apart from the model's name; the maintainer picked it from a muted, a smaller, a heavier and a slanted word, and asked for less slant than the font's italic and than `6°`.

---

## Not chosen

- **A chevron on both buttons.** It says at rest that a button opens, at the cost of two marks that say the same.
- **A chevron on the effort alone.** It marks the effort as the one control that opens, when both do.
- **Bars of the effort's level before its name.** Their count follows the model, so a person reads them anew for each model.
- **The provider and the model parted by space alone, by a dot, or the provider in a filled chip.** Space alone reads as one name (`Anthropic Sonnet 5.5`); a dot puts the provider, the model and the effort on one level; a chip is a filled block among buttons whose ground means the pointer.
- **The provider only when more than one is connected.** The button would grow the day a second provider is.

---

## Consequences

- [specs/UIUX.md](../../specs/UIUX.md) has an `EffortSelector` beside the `ModelSelector`.
- The segmented control stays in the `ViewPanel` alone.
- A model whose catalog entry names no provider shows its name alone.
- With no chevron, a person who has not yet moved the pointer over the footer sees words, not buttons.
