# 009. The window is one neutral ground and a narrow column

Decided: 2026-11-30

---

## The problem

The first cut of the window drew a near-black sidebar beside a lighter conversation, a reading column of 760 points, and one card for every tool call. Opened on screen, it read as neither simple nor refined. Three whole looks were drawn side by side for the maintainer to pick from: a lighter sheet floating on a dark glass sidebar, one warm ground with replies set in a serif in a narrow column, and a rail that strings a Run's steps on one line.

---

## The choice

The maintainer picked the structure of the second look with the color and the type of the first.

- The side panes and the conversation share one ground, and a hairline alone parts them; since 2026-12-09 nothing parts the right sidebar, whose cards have an edge of their own. One ground removes the hard edge between a dark slab and the conversation, which drew the eye more than anything said in the window.
- The reading column is 660 points at most, with the conversation's text at 15 points and a line height of 1.66. A narrow column makes a long reply easy to read and leaves quiet room on both sides of a wide window.
- The color is neutral: one ink at an opacity for every gray, with no warm tint and no accent hue. Since 2026-12-09 the parts of a request have five muted hues, since the maintainer could not tell five grays apart.
- The type is the system's sans, for replies as for controls. A neutral ink and the system's type keep the window native and calm.
- The work between two messages folds to one line once a reply follows it, with a hairline between the line and the reply since 2026-12-08. What the person asked and what the model answered then sit next to each other, and every step stays one click away.

---

## Not chosen

- **A lighter sheet on a dark glass sidebar.** It keeps two grounds and the edge between them, which is the structure the first cut already had.
- **A warm ground with replies in a serif.** Its structure was picked; its tint and its serif were not.
- **A rail that strings a Run's steps on one line.** It has the most character of the three and reads as an instrument more than as a calm place to work.

---

## Consequences

- [specs/UIUX.md](../../specs/UIUX.md) states the ground, the column, the type and the grays, and the window's code follows it.
- A side pane has no ground and no material of its own, so the system's translucent sidebar is not used.
- A tool call is never a card and never a node on a rail.
